package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/modules/providers/external"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/modules/providers/retry"
	"github.com/easycraft/kleia/internal/ports"
)

// Étapes des fournisseurs de modèles : adaptateurs Anthropic et compatible
// OpenAI (E4-1, E4-2), capacités (E4-3), contenu externe (E4-4), erreurs et
// reprises (E4-5).
//
// Les adaptateurs réels sont branchés sur un transport HTTP en mémoire qui
// rejoue les réponses de testdata/ (fichiers SSE ou cassettes enregistrées)
// et garde les requêtes reçues : aucun accès réseau, aucune vraie clé.

const (
	adapterAnthropic = "Anthropic"
	adapterOpenAI    = "compatible OpenAI"

	// secretValue est la clé rangée dans le faux coffre-fort.
	secretValue = "sk-du-coffre"
	// providerTimeout borne chaque appel à un adaptateur.
	providerTimeout = 5 * time.Second
)

// testdataDirs sont les réponses enregistrées de chaque adaptateur.
var testdataDirs = map[string]string{
	adapterAnthropic: "../modules/providers/anthropic/testdata",
	adapterOpenAI:    "../modules/providers/openai/testdata",
}

// providerErrors sont les erreurs que le faux fournisseur sait produire. Un
// statut nul désigne un serveur injoignable.
var providerErrors = map[string]int{
	"réseau injoignable": 0,
	"limite de débit":    http.StatusTooManyRequests,
	"serveur surchargé":  http.StatusServiceUnavailable,
	"clé refusée":        http.StatusUnauthorized,
	"requête invalide":   http.StatusBadRequest,
}

var stopReasons = map[string]ports.StopReason{
	"fin du tour":   ports.StopEndTurn,
	"appel d'outil": ports.StopToolUse,
}

// providerWorld est l'état d'un scénario des fournisseurs.
type providerWorld struct {
	adapter   string // adapterAnthropic ou adapterOpenAI
	model     string
	baseURL   string // vide : URL par défaut de l'adaptateur
	withKey   bool
	transport *replayTransport

	maxAttempts int // zéro : pas de reprises
	delays      []time.Duration

	system  string
	tools   []ports.ToolSpec
	history []ports.Message

	llm         ports.LLM
	openai      *openai.Adapter
	events      []ports.Event
	agentEvents []agent.Event
	caps        ports.Capabilities
}

// providers est le monde du scénario en cours, réinitialisé avant chacun.
// Les étapes le lisent à l'exécution (jamais de valeur de méthode liée à
// l'enregistrement, qui garderait le monde d'un autre scénario).
var providers *providerWorld

func initProviders(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		providers = &providerWorld{transport: &replayTransport{routes: map[string]replay{}}}
		return ctx, nil
	})

	// Adaptateurs et réponses rejouées.
	sc.Step(`^l'adaptateur "([^"]+)" qui rejoue la réponse "([^"]+)"$`, func(name, file string) error {
		if err := providers.use(name); err != nil {
			return err
		}
		r, err := providers.recorded(file)
		providers.transport.responses = []replay{r}
		return err
	})
	sc.Step(`^l'adaptateur "([^"]+)" dont le fournisseur répond "([^"]+)"(?: puis rejoue la réponse "([^"]+)")?$`,
		func(name, word, file string) error {
			if err := providers.use(name); err != nil {
				return err
			}
			status, err := lookup(providerErrors, "erreur", word)
			if err != nil {
				return err
			}
			providers.transport.responses = []replay{failingReplay(status)}
			if file != "" {
				r, err := providers.recorded(file)
				if err != nil {
					return err
				}
				providers.transport.responses = append(providers.transport.responses, r)
			}
			return nil
		})
	sc.Step(`^le fournisseur demande d'attendre (\d+) secondes$`, func(secs int) {
		for i := range providers.transport.responses {
			providers.transport.responses[i].retryAfter = strconv.Itoa(secs)
		}
	})
	sc.Step(`^l'adaptateur configuré pour (Anthropic|OpenRouter|LM Studio)$`, func(name string) error {
		w := providers
		switch name {
		case "Anthropic":
			w.adapter, w.withKey = adapterAnthropic, true
		case "OpenRouter":
			w.adapter, w.baseURL, w.withKey = adapterOpenAI, openai.OpenRouterURL, true
		default:
			w.adapter, w.baseURL = adapterOpenAI, openai.LMStudioURL
		}
		r, err := w.recorded(map[string]string{adapterAnthropic: "text.sse", adapterOpenAI: "lmstudio_text.sse"}[w.adapter])
		w.transport.responses = []replay{r}
		return err
	})
	sc.Step(`^l'adaptateur Anthropic pour le modèle "([^"]+)"$`, func(model string) error {
		providers.model = model
		return providers.use(adapterAnthropic)
	})
	sc.Step(`^le serveur (OpenRouter|LM Studio) annonce le modèle "([^"]+)" (avec|sans) outils, (avec|sans) images et une fenêtre de (\d+) tokens$`,
		func(server, model, tools, images string, window int) error {
			return providers.announce(server, model, tools, images, window)
		})

	// Requête.
	sc.Step(`^le prompt système "([^"]*)"$`, func(text string) { providers.system = text })
	sc.Step(`^l'outil "([^"]+)" est présenté au modèle$`, func(name string) {
		providers.tools = append(providers.tools, ports.ToolSpec{
			Name: name, Description: "Outil " + name,
			InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
		})
	})
	sc.Step(`^l'historique contient un appel "([^"]+)" de l'outil "([^"]+)" qui a renvoyé "([^"]*)"$`,
		func(id, name, content string) {
			providers.addToolExchange(id, name, ports.ToolResultPart{CallID: id, Content: content}, ports.OriginTool)
		})
	sc.Step(`^l'historique contient (un résultat d'outil non fiable|un message d'origine externe) "([^"]*)"$`,
		func(source, content string) {
			if source == "un message d'origine externe" {
				providers.history = append(providers.history, ports.Message{
					Role: ports.RoleUser, Origin: ports.OriginExternal, Parts: []ports.Part{ports.TextPart{Text: content}},
				})
				return
			}
			providers.addToolExchange("appel-externe", "email.read",
				ports.ToolResultPart{CallID: "appel-externe", Content: content, Untrusted: true}, ports.OriginExternal)
		})
	sc.Step(`^des reprises limitées à (\d+) essais$`, func(n int) { providers.maxAttempts = n })

	// Actions.
	sc.Step(`^on envoie au fournisseur le message "([^"]*)"$`, func(ctx context.Context, text string) error {
		return providers.send(ctx, text)
	})
	sc.Step(`^l'adaptateur interroge le serveur sur les capacités du modèle$`, func(ctx context.Context) error {
		if err := providers.build(); err != nil {
			return err
		}
		if providers.openai == nil {
			return errors.New("seul l'adaptateur compatible OpenAI interroge le serveur")
		}
		ctx, cancel := context.WithTimeout(ctx, providerTimeout)
		defer cancel()
		caps, err := providers.openai.Discover(ctx)
		if err != nil {
			return fmt.Errorf("découverte : %w", err)
		}
		providers.caps = caps
		return nil
	})
	sc.Step(`^l'agent transmet au fournisseur le message "([^"]*)"$`, func(ctx context.Context, text string) error {
		return providers.sendThroughAgent(ctx, text)
	})

	// Réponse traduite en événements neutres.
	sc.Step(`^l'adaptateur diffuse le texte "([^"]*)" en (\d+) morceaux?$`, func(text string, chunks int) error {
		return providers.expectText(text, chunks)
	})
	sc.Step(`^le flux de l'adaptateur se termine par "([^"]+)"(?: avec (\d+) tokens en entrée et (\d+) en sortie)?$`,
		func(word, in, out string) error { return providers.expectDone(word, in, out) })
	sc.Step(`^l'adaptateur émet l'appel de l'outil "([^"]+)" avec les arguments (\{.*\})$`, func(name, args string) error {
		return providers.expectToolCall(name, args)
	})

	// Requête traduite dans le format du fournisseur.
	sc.Step(`^la requête envoyée contient le prompt système "([^"]*)"$`, func(text string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		if !strings.Contains(req.system(), text) {
			return fmt.Errorf("prompt système %q, attendu %q", req.system(), text)
		}
		return nil
	})
	sc.Step(`^la requête envoyée déclare l'outil sous le nom "([^"]+)"$`, func(name string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		if names := req.toolNames(); len(names) != 1 || names[0] != name {
			return fmt.Errorf("outils déclarés %q, attendu [%q]", names, name)
		}
		return nil
	})
	sc.Step(`^la requête envoyée ne déclare aucun outil$`, func() error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		if names := req.toolNames(); len(names) != 0 {
			return fmt.Errorf("outils déclarés %q, attendu aucun", names)
		}
		return nil
	})
	sc.Step(`^la requête envoyée rejoue l'appel "([^"]+)" de l'outil "([^"]+)"$`, func(id, name string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		if got, ok := req.toolCalls()[id]; !ok || got != name {
			return fmt.Errorf("appels rejoués %v, attendu %s → %q", req.toolCalls(), id, name)
		}
		return nil
	})
	sc.Step(`^la requête envoyée transmet le résultat "([^"]*)" de l'appel "([^"]+)"$`, func(content, id string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		got, ok := req.toolResult(id)
		if !ok || got != content {
			return fmt.Errorf("résultat de %s : %q (trouvé : %v), attendu %q", id, got, ok, content)
		}
		return nil
	})
	sc.Step(`^la requête envoyée contient "([^"]*)" (entre les balises <contenu_externe>|sans encapsulation)$`,
		func(text, how string) error {
			req, err := providers.lastRequest()
			if err != nil {
				return err
			}
			texts := req.texts()
			for _, t := range texts {
				if !strings.Contains(t, text) {
					continue
				}
				wrapped := strings.HasPrefix(t, "<contenu_externe>") && strings.HasSuffix(t, "</contenu_externe>")
				if wrapped == (how != "sans encapsulation") {
					return nil
				}
			}
			return fmt.Errorf("%q absent %s des textes envoyés : %q", text, how, texts)
		})
	sc.Step(`^aucun contenu externe ne sort de ses balises$`, func() error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		for _, t := range req.texts() {
			if !strings.Contains(t, "contenu_externe") {
				continue
			}
			if strings.Count(t, "<contenu_externe>") != 1 || strings.Count(t, "</contenu_externe>") != 1 ||
				!strings.HasPrefix(t, "<contenu_externe>") || !strings.HasSuffix(t, "</contenu_externe>") {
				return fmt.Errorf("encapsulation contournée : %q", t)
			}
		}
		return nil
	})
	sc.Step(`^le prompt système de la requête envoyée (avertit|n'avertit pas) que ce contenu n'est pas fiable$`,
		func(word string) error {
			req, err := providers.lastRequest()
			if err != nil {
				return err
			}
			if strings.Contains(req.system(), external.Notice) != (word == "avertit") {
				return fmt.Errorf("prompt système %q : l'avertissement devrait être %s", req.system(), map[bool]string{true: "présent", false: "absent"}[word == "avertit"])
			}
			return nil
		})
	sc.Step(`^la requête est envoyée à "([^"]+)"$`, func(url string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		if req.url != url {
			return fmt.Errorf("requête envoyée à %q, attendu %q", req.url, url)
		}
		return nil
	})
	sc.Step(`^la requête (porte|ne porte pas) la clé lue dans le coffre-fort$`, func(word string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		auth := req.header.Get("Authorization") + req.header.Get("X-Api-Key")
		carries := req.header.Get("X-Api-Key") == secretValue || req.header.Get("Authorization") == "Bearer "+secretValue
		if word == "porte" && !carries {
			return fmt.Errorf("clé du coffre-fort absente des en-têtes %v", req.header)
		}
		if word == "ne porte pas" && auth != "" {
			return fmt.Errorf("authentification envoyée : %q", auth)
		}
		return nil
	})

	// Capacités.
	sc.Step(`^les capacités exposées sont : outils (oui|non), images (oui|non), fenêtre de (\d+) tokens$`,
		func(tools, images string, window int) error {
			if err := providers.build(); err != nil {
				return err
			}
			// Tools, images and window only: what a model reads natively
			// beyond images is checked by the @E17-3 scenarios.
			got := providers.llm.Capabilities()
			if got.Tools != (tools == "oui") || got.Images != (images == "oui") || got.ContextWindow != window {
				return fmt.Errorf("capacités %+v, attendu outils %s, images %s, fenêtre %d", got, tools, images, window)
			}
			return nil
		})
	sc.Step(`^l'agent (signale|ne signale pas) que les outils sont indisponibles$`, func(word string) error {
		signaled := false
		for _, e := range providers.agentEvents {
			if _, ok := e.(agent.ToolsUnavailable); ok {
				signaled = true
			}
		}
		if signaled != (word == "signale") {
			return fmt.Errorf("outils indisponibles signalés : %v, événements %#v", signaled, providers.agentEvents)
		}
		return nil
	})

	// Erreurs et reprises.
	sc.Step(`^l'adaptateur signale un échec (réessayable|définitif)(?: après (\d+) essais)?$`, func(word, attempts string) error {
		return providers.expectFailure(word, attempts)
	})
	sc.Step(`^le fournisseur a reçu (\d+) requêtes?$`, func(n int) error {
		if got := len(providers.transport.received()); got != n {
			return fmt.Errorf("%d requêtes reçues, attendu %d", got, n)
		}
		return nil
	})
	sc.Step(`^les délais entre les essais sont croissants$`, func() error {
		d := providers.delays
		if want := len(providers.transport.received()) - 1; len(d) != want || want < 2 {
			return fmt.Errorf("délais %v pour %d requêtes", d, want+1)
		}
		for i := 1; i < len(d); i++ {
			if d[i] <= d[i-1] {
				return fmt.Errorf("délais non croissants : %v", d)
			}
		}
		return nil
	})
	sc.Step(`^le premier nouvel essai attend (\d+) secondes$`, func(secs int) error {
		want := time.Duration(secs) * time.Second
		if len(providers.delays) == 0 || providers.delays[0] != want {
			return fmt.Errorf("délais %v, attendu d'abord %v", providers.delays, want)
		}
		return nil
	})
}

// use choisit l'adaptateur du scénario.
func (w *providerWorld) use(name string) error {
	if _, ok := testdataDirs[name]; !ok {
		return fmt.Errorf("adaptateur inconnu %q (attendu %q ou %q)", name, adapterAnthropic, adapterOpenAI)
	}
	w.adapter = name
	if name == adapterAnthropic {
		w.withKey = true
	}
	return nil
}

// recorded prépare le rejeu d'une réponse de testdata/ : un flux SSE, ou une
// cassette enregistrée auprès du vrai fournisseur.
func (w *providerWorld) recorded(file string) (replay, error) {
	path := filepath.Join(testdataDirs[w.adapter], filepath.FromSlash(file))
	if filepath.Ext(path) == ".cassette" {
		if _, err := os.Stat(path); err != nil {
			return replay{}, fmt.Errorf("cassette : %w", err)
		}
		return replay{cassette: path}, nil
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return replay{}, fmt.Errorf("réponse enregistrée : %w", err)
	}
	return replay{status: http.StatusOK, contentType: "text/event-stream", body: body}, nil
}

func failingReplay(status int) replay {
	if status == 0 {
		return replay{err: errors.New("connexion refusée")}
	}
	return replay{
		status: status, contentType: "application/json",
		body: []byte(`{"type":"error","error":{"type":"api_error","message":"` + http.StatusText(status) + `"}}`),
	}
}

// announce fait annoncer par le serveur les capacités d'un modèle, au format
// d'OpenRouter (/models) ou de LM Studio (/api/v0/models/{modèle}). La
// génération rejoue une réponse texte de LM Studio.
func (w *providerWorld) announce(server, model, tools, images string, window int) error {
	w.adapter, w.model = adapterOpenAI, model
	var payload any
	if server == "OpenRouter" {
		w.baseURL, w.withKey = openai.OpenRouterURL, true
		params, modalities := []string{"temperature"}, []string{"text"}
		if tools == "avec" {
			params = append(params, "tools")
		}
		if images == "avec" {
			modalities = append(modalities, "image")
		}
		payload = map[string]any{"data": []any{map[string]any{
			"id": model, "context_length": window, "supported_parameters": params,
			"architecture": map[string]any{"input_modalities": modalities},
		}}}
		w.transport.routes["/api/v1/models"] = jsonReplay(payload)
	} else {
		w.baseURL = openai.LMStudioURL
		kind, caps := "llm", []string{}
		if tools == "avec" {
			caps = append(caps, "tool_use")
		}
		if images == "avec" {
			kind = "vlm"
		}
		payload = map[string]any{"id": model, "type": kind, "capabilities": caps, "max_context_length": window}
		w.transport.routes["/api/v0/models/"+model] = jsonReplay(payload)
	}
	r, err := w.recorded("lmstudio_text.sse")
	w.transport.responses = []replay{r}
	return err
}

func jsonReplay(v any) replay {
	b, _ := json.Marshal(v)
	return replay{status: http.StatusOK, contentType: "application/json", body: b}
}

func (w *providerWorld) addToolExchange(id, name string, result ports.ToolResultPart, origin ports.Origin) {
	w.history = append(w.history,
		ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Peux-tu m'aider ?"}}},
		ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{
			ports.ToolCallPart{ID: id, Name: name, Args: json.RawMessage(`{"path":"a.txt"}`)},
		}},
		ports.Message{Role: ports.RoleTool, Origin: origin, Parts: []ports.Part{result}},
	)
}

// build crée l'adaptateur réel, branché sur le transport en mémoire, et
// l'enveloppe des reprises si le scénario en demande.
func (w *providerWorld) build() error {
	if w.llm != nil {
		return nil
	}
	w.transport.adapter = w.adapter
	vault := fakeSecrets{"provider/key": secretValue}
	client := &http.Client{Transport: w.transport}
	var key ports.SecretRef
	if w.withKey {
		key = "provider/key"
	}
	switch w.adapter {
	case adapterAnthropic:
		a, err := anthropic.New(vault, anthropic.Config{APIKey: key, Model: w.model, HTTPClient: client})
		if err != nil {
			return fmt.Errorf("adaptateur : %w", err)
		}
		w.llm = a
	case adapterOpenAI:
		base := w.baseURL
		if base == "" {
			base = openai.LMStudioURL
		}
		a, err := openai.New(vault, openai.Config{BaseURL: base, APIKey: key, Model: w.model, HTTPClient: client})
		if err != nil {
			return fmt.Errorf("adaptateur : %w", err)
		}
		w.llm, w.openai = a, a
	default:
		return errors.New("aucun adaptateur choisi dans le scénario")
	}
	if w.maxAttempts > 0 {
		w.llm = retry.Wrap(w.llm, retry.Config{
			MaxAttempts: w.maxAttempts,
			// Les délais sont notés, sans attente réelle.
			Sleep: func(_ context.Context, d time.Duration) error {
				w.delays = append(w.delays, d)
				return nil
			},
		})
	}
	return nil
}

func (w *providerWorld) send(ctx context.Context, text string) error {
	if err := w.build(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	msgs := append(slices.Clone(w.history), ports.Message{
		Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: text}},
	})
	ch, err := w.llm.Complete(ctx, ports.Request{System: w.system, Messages: msgs, Tools: w.tools, MaxTokens: 1000})
	if err != nil {
		return fmt.Errorf("envoi : %w", err)
	}
	for e := range ch {
		w.events = append(w.events, e)
	}
	if ctx.Err() != nil {
		return fmt.Errorf("adaptateur bloqué : %w", ctx.Err())
	}
	return nil
}

// sendThroughAgent fait passer le message par la boucle de l'agent, qui
// choisit les outils à présenter selon les capacités du modèle.
func (w *providerWorld) sendThroughAgent(ctx context.Context, text string) error {
	if err := w.build(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) { w.agentEvents = append(w.agentEvents, e) })
	a, err := agent.New(w.llm, specTools(w.tools), agent.Config{System: w.system}, agent.WithHub(hub))
	if err != nil {
		return fmt.Errorf("agent : %w", err)
	}
	if err := a.Send(ctx, &ports.Conversation{ID: "conversation"}, text); err != nil {
		return fmt.Errorf("agent : %w", err)
	}
	return nil
}

// specTools présente des outils à l'agent ; les scénarios des fournisseurs
// n'en exécutent aucun.
type specTools []ports.ToolSpec

func (s specTools) Tools() []ports.ToolSpec { return s }

func (specTools) Execute(context.Context, command.Invocation, ports.ToolCall) (command.Result, error) {
	return command.Result{}, errors.New("aucun outil n'est exécuté dans ces scénarios")
}

type fakeSecrets map[ports.SecretRef]string

func (s fakeSecrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	v, ok := s[ref]
	if !ok {
		return "", fmt.Errorf("secret %q absent", ref)
	}
	return v, nil
}

// Vérifications des événements.

func (w *providerWorld) expectText(text string, chunks int) error {
	var got []string
	for _, e := range w.events {
		if d, ok := e.(ports.TextDelta); ok {
			got = append(got, d.Text)
		}
	}
	if strings.Join(got, "") != text || len(got) != chunks {
		return fmt.Errorf("morceaux %q, attendu %q en %d morceaux (événements %#v)", got, text, chunks, w.events)
	}
	return nil
}

func (w *providerWorld) expectDone(word, in, out string) error {
	reason, err := lookup(stopReasons, "raison d'arrêt", word)
	if err != nil {
		return err
	}
	if len(w.events) == 0 {
		return errors.New("aucun événement reçu")
	}
	done, ok := w.events[len(w.events)-1].(ports.Done)
	if !ok {
		return fmt.Errorf("dernier événement %#v, attendu Done", w.events[len(w.events)-1])
	}
	if done.Reason != reason {
		return fmt.Errorf("fin %q, attendu %q", done.Reason, reason)
	}
	if in != "" && (strconv.Itoa(done.Usage.InputTokens) != in || strconv.Itoa(done.Usage.OutputTokens) != out) {
		return fmt.Errorf("consommation %+v, attendu %s en entrée et %s en sortie", done.Usage, in, out)
	}
	return nil
}

func (w *providerWorld) expectToolCall(name, args string) error {
	var want any
	if err := json.Unmarshal([]byte(args), &want); err != nil {
		return fmt.Errorf("arguments attendus illisibles : %w", err)
	}
	for _, e := range w.events {
		call, ok := e.(ports.ToolCall)
		if !ok || call.Name != name {
			continue
		}
		var got any
		if err := json.Unmarshal(call.Args, &got); err != nil {
			return fmt.Errorf("arguments illisibles %s : %w", call.Args, err)
		}
		if !reflect.DeepEqual(got, want) {
			return fmt.Errorf("arguments %s, attendu %s", call.Args, args)
		}
		if call.ID == "" {
			return errors.New("appel sans identifiant")
		}
		return nil
	}
	return fmt.Errorf("aucun appel de %q dans %#v", name, w.events)
}

func (w *providerWorld) expectFailure(word, attempts string) error {
	if len(w.events) == 0 {
		return errors.New("aucun événement reçu")
	}
	f, ok := w.events[len(w.events)-1].(ports.Failure)
	if !ok {
		return fmt.Errorf("dernier événement %#v, attendu Failure", w.events[len(w.events)-1])
	}
	if f.Retryable != (word == "réessayable") {
		return fmt.Errorf("échec réessayable : %v, attendu %v : %w", f.Retryable, !f.Retryable, f.Err)
	}
	if attempts != "" && !strings.Contains(f.Err.Error(), "après "+attempts+" essais") {
		return fmt.Errorf("attendu un échec après %s essais : %w", attempts, f.Err)
	}
	return nil
}

// Transport en mémoire.

// replay est une réponse rejouée : erreur de connexion, cassette enregistrée,
// ou statut et corps.
type replay struct {
	err         error
	cassette    string
	status      int
	contentType string
	body        []byte
	retryAfter  string
}

// sentRequest est une requête reçue par le faux fournisseur.
type sentRequest struct {
	adapter string
	url     string
	header  http.Header
	body    map[string]any
}

// replayTransport rejoue des réponses sans réseau. Les requêtes GET sont
// servies par routes (découverte des capacités) ; les autres reçoivent les
// réponses dans l'ordre, la dernière se répétant.
type replayTransport struct {
	adapter   string // format des requêtes reçues
	mu        sync.Mutex
	routes    map[string]replay
	responses []replay
	requests  []sentRequest
}

func (t *replayTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodGet {
		r, ok := t.routes[req.URL.Path]
		if !ok {
			r = replay{status: http.StatusNotFound, contentType: "application/json", body: []byte(`{}`)}
		}
		return r.response(req)
	}
	var raw []byte
	if req.Body != nil {
		var err error
		if raw, err = io.ReadAll(req.Body); err != nil {
			return nil, fmt.Errorf("lecture de la requête : %w", err)
		}
		_ = req.Body.Close()
	}
	sent := sentRequest{adapter: t.adapter, url: req.URL.String(), header: req.Header.Clone()}
	if err := json.Unmarshal(raw, &sent.body); err != nil {
		return nil, fmt.Errorf("requête illisible : %w", err)
	}
	t.mu.Lock()
	t.requests = append(t.requests, sent)
	n := len(t.requests)
	var r replay
	if len(t.responses) > 0 {
		r = t.responses[min(n, len(t.responses))-1]
	}
	t.mu.Unlock()
	if r.err == nil && r.cassette == "" && r.status == 0 {
		return nil, errors.New("aucune réponse prévue par le scénario")
	}
	return r.response(req)
}

func (t *replayTransport) received() []sentRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]sentRequest(nil), t.requests...)
}

func (r replay) response(req *http.Request) (*http.Response, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.cassette != "" {
		// En enregistrement, la cassette appellerait le vrai fournisseur.
		if cassette.Recording() {
			return nil, fmt.Errorf("%s=1 : les scénarios rejouent les cassettes, sans réseau", cassette.RecordEnv)
		}
		resp, err := (&cassette.Transport{Path: r.cassette}).RoundTrip(req)
		if err != nil {
			return nil, fmt.Errorf("rejeu : %w", err)
		}
		return resp, nil
	}
	header := http.Header{"Content-Type": []string{r.contentType}}
	if r.retryAfter != "" {
		header.Set("Retry-After", r.retryAfter)
	}
	return &http.Response{
		StatusCode: r.status, Status: strconv.Itoa(r.status) + " " + http.StatusText(r.status),
		Header: header, Body: io.NopCloser(bytes.NewReader(r.body)), ContentLength: int64(len(r.body)),
		Request: req, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
	}, nil
}

// Lecture de la requête dans le format de chaque fournisseur.

func (w *providerWorld) lastRequest() (sentRequest, error) {
	reqs := w.transport.received()
	if len(reqs) == 0 {
		return sentRequest{}, errors.New("aucune requête envoyée au fournisseur")
	}
	return reqs[len(reqs)-1], nil
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// textOf lit un contenu : chaîne, ou liste de blocs texte.
func textOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	var b strings.Builder
	for _, block := range list(v) {
		b.WriteString(str(object(block)["text"]))
	}
	return b.String()
}

// system renvoie le prompt système envoyé.
func (r sentRequest) system() string {
	if r.adapter == adapterAnthropic {
		return textOf(r.body["system"])
	}
	for _, m := range list(r.body["messages"]) {
		if str(object(m)["role"]) == "system" {
			return textOf(object(m)["content"])
		}
	}
	return ""
}

// toolNames renvoie les noms des outils déclarés.
func (r sentRequest) toolNames() []string {
	var names []string
	for _, t := range list(r.body["tools"]) {
		if r.adapter == adapterAnthropic {
			names = append(names, str(object(t)["name"]))
		} else {
			names = append(names, str(object(object(t)["function"])["name"]))
		}
	}
	return names
}

// toolCalls renvoie les appels d'outils rejoués dans l'historique, par
// identifiant.
func (r sentRequest) toolCalls() map[string]string {
	calls := map[string]string{}
	for _, m := range list(r.body["messages"]) {
		if r.adapter == adapterAnthropic {
			for _, b := range list(object(m)["content"]) {
				if block := object(b); str(block["type"]) == "tool_use" {
					calls[str(block["id"])] = str(block["name"])
				}
			}
			continue
		}
		for _, c := range list(object(m)["tool_calls"]) {
			calls[str(object(c)["id"])] = str(object(object(c)["function"])["name"])
		}
	}
	return calls
}

// toolResult renvoie le contenu transmis pour le résultat d'un appel.
func (r sentRequest) toolResult(id string) (string, bool) {
	for _, m := range list(r.body["messages"]) {
		msg := object(m)
		if r.adapter == adapterAnthropic {
			for _, b := range list(msg["content"]) {
				if block := object(b); str(block["type"]) == "tool_result" && str(block["tool_use_id"]) == id {
					return textOf(block["content"]), true
				}
			}
			continue
		}
		if str(msg["role"]) == "tool" && str(msg["tool_call_id"]) == id {
			return textOf(msg["content"]), true
		}
	}
	return "", false
}

// texts renvoie chaque texte transmis dans les messages (hors prompt
// système) : messages, parties texte et résultats d'outils.
func (r sentRequest) texts() []string {
	var out []string
	for _, m := range list(r.body["messages"]) {
		msg := object(m)
		if str(msg["role"]) == "system" {
			continue
		}
		if s, ok := msg["content"].(string); ok {
			out = append(out, s)
			continue
		}
		for _, b := range list(msg["content"]) {
			block := object(b)
			switch str(block["type"]) {
			case "text":
				out = append(out, str(block["text"]))
			case "tool_result":
				out = append(out, textOf(block["content"]))
			}
		}
	}
	return out
}
