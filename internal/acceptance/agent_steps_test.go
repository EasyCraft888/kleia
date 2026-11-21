package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Étapes de la boucle de l'agent : réponse et historique (E3-2), appels
// d'outils (E3-3), limite de tours et annulation (E3-4), provenance (E3-5),
// flux d'événements (E3-6) et résumé (E3-7).
//
// L'agent tourne avec un faux LLM (llmtest) dont les réponses sont décrites
// par une table, et avec le vrai cœur du monde partagé (politique, Command,
// registre), dont les validations passent par le Hub de l'agent.
//
// Grammaire de la table « le modèle répond successivement » : chaque ligne
// ajoute un élément à la réponse de son tour, dans l'ordre.
//
//	texte "…"             un morceau de texte
//	appel outil {json}    un appel d'outil (arguments facultatifs : {})
//	échec "…"             le flux du modèle se termine sur cette erreur
//	attente               le modèle reste bloqué jusqu'à l'annulation
//
// Un tour qui contient un appel se termine par « outils demandés », sinon par
// « fin de tour ».

// agentToolTimeout est le délai maximum d'un outil dans ces scénarios : assez
// long pour qu'une annulation ne soit jamais prise pour un délai dépassé.
const agentToolTimeout = 5 * time.Second

// waitTimeout borne l'attente d'un point de blocage, pour qu'un scénario en
// échec ne bloque pas la suite.
const waitTimeout = 5 * time.Second

// agentWorld est l'état de l'agent pour un scénario.
type agentWorld struct {
	turns     []llmtest.Turn
	hangs     map[int]int // tour bloquant → nombre d'événements émis avant
	loopTool  string      // outil appelé à chaque tour, sans fin
	maxTurns  int
	window    int
	oldTurns  int
	oldWords  int
	summaryAt string // réponse du modèle chargé du résumé

	llm     *llmtest.LLM
	sumLLM  *llmtest.LLM
	agent   *agent.Agent
	conv    *ports.Conversation
	initial int // messages de la conversation avant le premier envoi

	blocked chan string // point de blocage atteint : « modèle » ou « outil »
	sendErr error

	mu     sync.Mutex
	events []agent.Event
}

var agentState *agentWorld

func newAgentWorld() *agentWorld {
	return &agentWorld{hangs: make(map[int]int), blocked: make(chan string, 4)}
}

func (w *agentWorld) record(_ ports.ConversationID, e agent.Event) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.events = append(w.events, e)
}

func (w *agentWorld) recorded() []agent.Event {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.events)
}

// setup assemble l'agent au premier envoi : la conversation, le faux LLM, le
// cœur du monde partagé avec ses validations relayées par le Hub, et le
// résumé.
func (w *agentWorld) setup() error {
	if w.agent != nil {
		return nil
	}
	hub := agent.NewHub(w.record)
	reg, err := buildRegistry(hub)
	if err != nil {
		return err
	}
	if w.loopTool != "" {
		limit := w.maxTurns
		if limit == 0 {
			limit = agent.DefaultMaxTurns
		}
		for i := range limit + 5 {
			w.turns = append(w.turns, llmtest.Calls("", llmtest.Call(fmt.Sprintf("boucle-%d", i), w.loopTool, `{}`)))
		}
	}
	caps := ports.Capabilities{Tools: true, ContextWindow: 200_000}
	if w.window > 0 {
		caps.ContextWindow = w.window
	}
	w.llm = llmtest.New(w.turns...).WithCapabilities(caps)
	var sumTurns []llmtest.Turn
	if w.summaryAt != "" {
		sumTurns = append(sumTurns, llmtest.Text(w.summaryAt))
	}
	w.sumLLM = llmtest.New(sumTurns...).WithCapabilities(caps)
	sum, err := summary.New(w.sumLLM, summary.Config{})
	if err != nil {
		return fmt.Errorf("résumé : %w", err)
	}
	a, err := agent.New(&blockingLLM{LLM: w.llm, world: w}, reg, agent.Config{MaxTurns: w.maxTurns},
		agent.WithHub(hub), agent.WithSummarizer(sum))
	if err != nil {
		return fmt.Errorf("agent : %w", err)
	}
	w.agent = a
	w.conv = &ports.Conversation{ID: "conversation", Contaminated: world.contaminated}
	at := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	for i := range w.oldTurns {
		text := fmt.Sprintf("Ancienne demande n°%d :%s", i+1, strings.Repeat(" blabla", w.oldWords))
		conversation.Append(w.conv, conversation.UserMessage(text), at)
		conversation.Append(w.conv, assistantText(fmt.Sprintf("Réponse n°%d.", i+1)), at)
	}
	w.initial = len(w.conv.Messages)
	return nil
}

// buildRegistry assemble le cœur du monde partagé comme world.build, mais
// avec l'Approver enveloppé par le Hub pour que les validations apparaissent
// dans le flux d'événements.
func buildRegistry(hub *agent.Hub) (*registry.Registry, error) {
	if world.core != nil {
		return nil, errors.New("le cœur a déjà été assemblé sans le Hub de l'agent")
	}
	p, err := policy.New(world.rules)
	if err != nil {
		return nil, fmt.Errorf("politique : %w", err)
	}
	c, err := command.NewCore(command.Deps{
		Policy: p, Approver: hub.Approver(world.approver), Journal: world.journal, Timeout: agentToolTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("cœur : %w", err)
	}
	reg := registry.New()
	for _, name := range world.order {
		cmd, err := c.Wrap(world.handlers[name])
		if err != nil {
			return nil, fmt.Errorf("outil %s : %w", name, err)
		}
		if err := reg.Register(cmd); err != nil {
			return nil, fmt.Errorf("registre : %w", err)
		}
	}
	world.core, world.registry = c, reg
	return reg, nil
}

// blockingLLM relaie le faux LLM et signale, pour un tour « attente », le
// moment où l'agent a reçu tous les événements qui précèdent le blocage.
type blockingLLM struct {
	*llmtest.LLM
	world *agentWorld
	calls int
}

func (l *blockingLLM) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	turn := l.calls
	l.calls++
	in, err := l.LLM.Complete(ctx, req)
	before, hangs := l.world.hangs[turn]
	if err != nil || !hangs {
		return in, err
	}
	out := make(chan ports.Event)
	go func() {
		defer close(out)
		sent := 0
		if before == 0 {
			l.world.blocked <- "modèle"
		}
		for e := range in {
			out <- e
			if sent++; sent == before {
				l.world.blocked <- "modèle"
			}
		}
	}()
	return out, nil
}

func assistantText(text string) ports.Message {
	return ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: text}}}
}

var (
	textRe = regexp.MustCompile(`^texte "(.*)"$`)
	callRe = regexp.MustCompile(`^appel (\S+)(?: (.+))?$`)
	failRe = regexp.MustCompile(`^échec "(.*)"$`)
)

// parseTurns traduit la table des réponses du modèle en tours du faux LLM.
func parseTurns(table *godog.Table) ([]llmtest.Turn, map[int]int, error) {
	var turns []llmtest.Turn
	hangs := make(map[int]int)
	ended := map[int]bool{}
	usage := ports.Usage{InputTokens: 10, OutputTokens: 5}
	for _, row := range table.Rows[1:] {
		n, err := strconv.Atoi(row.Cells[0].Value)
		if err != nil || n < 1 || n > len(turns)+1 || n < len(turns) {
			return nil, nil, fmt.Errorf("tour %q : les tours sont numérotés 1, 2, 3… dans l'ordre", row.Cells[0].Value)
		}
		if n == len(turns)+1 {
			turns = append(turns, llmtest.Turn{})
		}
		i := n - 1
		if ended[i] {
			return nil, nil, fmt.Errorf("tour %d : rien ne peut suivre « échec » ou « attente »", n)
		}
		t := &turns[i]
		cell := row.Cells[1].Value
		switch {
		case textRe.MatchString(cell):
			t.Events = append(t.Events, ports.TextDelta{Text: textRe.FindStringSubmatch(cell)[1]})
		case callRe.MatchString(cell):
			m := callRe.FindStringSubmatch(cell)
			args := m[2]
			if args == "" {
				args = "{}"
			}
			if !json.Valid([]byte(args)) {
				return nil, nil, fmt.Errorf("tour %d : arguments JSON invalides %s", n, args)
			}
			t.Events = append(t.Events, llmtest.Call(fmt.Sprintf("appel-%d-%d", n, len(t.Events)+1), m[1], args))
		case failRe.MatchString(cell):
			t.Events = append(t.Events, ports.Failure{Err: errors.New(failRe.FindStringSubmatch(cell)[1])})
			ended[i] = true
		case cell == "attente":
			hangs[i] = len(t.Events)
			t.Block = true
			ended[i] = true
		default:
			return nil, nil, fmt.Errorf("tour %d : réponse %q inconnue (attendu : texte \"…\", appel outil {…}, échec \"…\" ou attente)", n, cell)
		}
	}
	for i := range turns {
		if ended[i] {
			continue
		}
		reason := ports.StopEndTurn
		if slices.ContainsFunc(turns[i].Events, func(e ports.Event) bool { _, ok := e.(ports.ToolCall); return ok }) {
			reason = ports.StopToolUse
		}
		turns[i].Events = append(turns[i].Events, ports.Done{Reason: reason, Usage: usage})
	}
	return turns, hangs, nil
}

// Vocabulaire des messages.

var roleWords = map[ports.Role]string{
	ports.RoleUser:      "utilisateur",
	ports.RoleAssistant: "assistante",
	ports.RoleTool:      "outil",
}

var originWords = map[ports.Origin]string{
	ports.OriginUser:     "utilisateur",
	ports.OriginModel:    "modèle",
	ports.OriginTool:     "outil",
	ports.OriginExternal: "externe",
}

// render décrit un message : ses parties, séparées par « + ».
func render(m ports.Message) string {
	parts := make([]string, 0, len(m.Parts))
	for _, p := range m.Parts {
		switch p := p.(type) {
		case ports.TextPart:
			parts = append(parts, p.Text)
		case ports.ToolCallPart:
			parts = append(parts, "appel "+p.Name)
		case ports.ToolResultPart:
			parts = append(parts, p.Content)
		default:
			parts = append(parts, fmt.Sprintf("%T", p))
		}
	}
	return strings.Join(parts, " + ")
}

func statusWord(s command.Status) string {
	for word, st := range statuses {
		if st == s {
			return word
		}
	}
	return string(s)
}

// describe traduit un événement de l'agent dans le vocabulaire des scénarios.
func describe(e agent.Event) (kind, detail string) {
	switch e := e.(type) {
	case agent.TextDelta:
		return "texte", e.Text
	case agent.ToolCallStarted:
		return "appel d'outil", e.Call.Name
	case agent.ApprovalRequested:
		return "validation demandée", e.Request.Tool
	case agent.ApprovalResolved:
		if e.Verdict == ports.VerdictApproved {
			return "validation résolue", "approuvée"
		}
		return "validation résolue", "refusée"
	case agent.ToolCallFinished:
		return "fin d'appel", e.Name + " : " + statusWord(e.Status)
	case agent.Contaminated:
		return "contamination", ""
	case agent.ToolsUnavailable:
		return "outils indisponibles", ""
	case agent.Finished:
		if e.Err != nil {
			return "fin", "erreur"
		}
		return "fin", "succès"
	default:
		return fmt.Sprintf("%T", e), ""
	}
}

func (w *agentWorld) send(ctx context.Context, text string) error {
	if err := w.setup(); err != nil {
		return err
	}
	w.sendErr = w.agent.Send(ctx, w.conv, text)
	return nil
}

// sendAndCancel envoie le message, attend que la boucle soit bloquée au point
// attendu (réponse du modèle ou outil), puis annule la demande.
func (w *agentWorld) sendAndCancel(text, where string) error {
	if err := w.setup(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.agent.Send(ctx, w.conv, text) }()
	select {
	case got := <-w.blocked:
		if got != where {
			cancel()
			w.sendErr = <-done
			return fmt.Errorf("la boucle attend %s, pas %s", got, where)
		}
		cancel()
	case err := <-done:
		return fmt.Errorf("la demande s'est terminée sans attendre d'annulation : %w", err)
	case <-time.After(waitTimeout):
		return errors.New("la boucle n'a jamais attendu d'annulation")
	}
	select {
	case w.sendErr = <-done:
		return nil
	case <-time.After(waitTimeout):
		return errors.New("la demande ne s'est pas arrêtée après l'annulation")
	}
}

func (w *agentWorld) request(turn int) (ports.Request, error) {
	if w.llm == nil {
		return ports.Request{}, errors.New("aucun message envoyé")
	}
	reqs := w.llm.Requests()
	if turn < 1 || turn > len(reqs) {
		return ports.Request{}, fmt.Errorf("le modèle a été appelé %d fois, pas de tour %d", len(reqs), turn)
	}
	return reqs[turn-1], nil
}

func (w *agentWorld) lastRequest() (ports.Request, error) {
	if w.llm == nil {
		return ports.Request{}, errors.New("aucun message envoyé")
	}
	req, ok := w.llm.LastRequest()
	if !ok {
		return ports.Request{}, errors.New("le modèle n'a pas été appelé")
	}
	return req, nil
}

func initAgent(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		agentState = newAgentWorld()
		return ctx, nil
	})

	// Le modèle.
	sc.Step(`^le modèle répond successivement :$`, func(table *godog.Table) error {
		turns, hangs, err := parseTurns(table)
		if err != nil {
			return err
		}
		agentState.turns, agentState.hangs = turns, hangs
		return nil
	})
	sc.Step(`^le modèle demande "([^"]+)" à chaque tour, sans jamais conclure$`, func(name string) {
		agentState.loopTool = name
	})
	sc.Step(`^la limite de tours est (\d+|celle par défaut)$`, func(word string) error {
		if word == "celle par défaut" {
			return nil
		}
		n, err := strconv.Atoi(word)
		if err != nil {
			return fmt.Errorf("limite %q : %w", word, err)
		}
		agentState.maxTurns = n
		return nil
	})
	sc.Step(`^le modèle a une fenêtre de contexte de (\d+) tokens$`, func(n int) {
		agentState.window = n
	})
	sc.Step(`^le modèle résume les anciens messages par "([^"]+)"$`, func(text string) {
		agentState.summaryAt = text
	})
	sc.Step(`^la conversation compte déjà (\d+) échanges de (\d+) mots$`, func(turns, words int) {
		agentState.oldTurns, agentState.oldWords = turns, words
	})

	// Outils.
	sc.Step(`^l'outil "([^"]+)" travaille jusqu'à l'annulation$`, func(name string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		h.Fn = func(ctx context.Context, _ json.RawMessage) (command.Output, error) {
			agentState.blocked <- "outil"
			<-ctx.Done()
			return command.Output{}, ctx.Err()
		}
		return nil
	})

	// Actions.
	sc.Step(`^l'utilisateur envoie "([^"]*)"$`, func(ctx context.Context, text string) error {
		return agentState.send(ctx, text)
	})
	sc.Step(`^l'utilisateur envoie "([^"]*)" puis annule pendant (la réponse du modèle|l'exécution de l'outil)$`,
		func(text, where string) error {
			point := "modèle"
			if where == "l'exécution de l'outil" {
				point = "outil"
			}
			return agentState.sendAndCancel(text, point)
		})

	// Vérifications : réponse et historique.
	sc.Step(`^l'assistante répond "([^"]*)"$`, func(text string) error {
		w := agentState
		if w.sendErr != nil {
			return fmt.Errorf("la demande a échoué : %w", w.sendErr)
		}
		last := w.conv.Messages[len(w.conv.Messages)-1]
		if last.Role != ports.RoleAssistant || conversation.Text(last) != text {
			return fmt.Errorf("dernier message : %s %q, attendu la réponse %q", roleWords[last.Role], render(last), text)
		}
		return nil
	})
	sc.Step(`^l'historique de la conversation contient, dans l'ordre :$`, func(table *godog.Table) error {
		var want, got []string
		for _, row := range table.Rows[1:] {
			want = append(want, fmt.Sprintf("%s | %s | %s", row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value))
		}
		for _, m := range agentState.conv.Messages[agentState.initial:] {
			got = append(got, fmt.Sprintf("%s | %s | %s", roleWords[m.Role], originWords[m.Origin], render(m)))
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("historique :\n  %s\nattendu :\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
		return nil
	})
	sc.Step(`^au tour (\d+), le modèle reçoit les résultats suivants :$`, func(turn int, table *godog.Table) error {
		req, err := agentState.request(turn)
		if err != nil {
			return err
		}
		return expectResults(req, table)
	})

	// Vérifications : limite de tours et annulation.
	sc.Step(`^la demande s'arrête avec le message "([^"]+)"$`, func(text string) error {
		if err := agentState.sendErr; err == nil || !strings.Contains(err.Error(), text) {
			return fmt.Errorf("%s, attendu un message contenant %q", outcomeText(err), text)
		}
		return nil
	})
	sc.Step(`^le modèle a été appelé (\d+) fois$`, func(n int) error {
		if agentState.llm == nil {
			return errors.New("aucun message envoyé")
		}
		if got := len(agentState.llm.Requests()); got != n {
			return fmt.Errorf("modèle appelé %d fois, attendu %d", got, n)
		}
		return nil
	})
	sc.Step(`^l'outil "([^"]+)" a été exécuté (\d+) fois$`, func(name string, n int) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		if got := len(h.Calls()); got != n {
			return fmt.Errorf("outil exécuté %d fois, attendu %d", got, n)
		}
		return nil
	})
	sc.Step(`^la demande est annulée$`, func() error {
		if !errors.Is(agentState.sendErr, context.Canceled) {
			return fmt.Errorf("%s, attendu une annulation", outcomeText(agentState.sendErr))
		}
		return nil
	})
	sc.Step(`^l'exécution de "([^"]+)" se termine par "([^"]+)"$`, func(name, word string) error {
		want, err := lookup(statuses, "issue", word)
		if err != nil {
			return err
		}
		for _, e := range agentState.recorded() {
			if f, ok := e.(agent.ToolCallFinished); ok && f.Name == name {
				if f.Status != want {
					return fmt.Errorf("issue %q, attendu %q", f.Status, want)
				}
				return nil
			}
		}
		return fmt.Errorf("aucune fin d'appel de %q", name)
	})

	// Vérifications : provenance.
	sc.Step(`^la conversation est marquée contaminée$`, func() error {
		if !agentState.conv.Contaminated {
			return errors.New("la conversation n'est pas contaminée")
		}
		return nil
	})

	// Vérifications : flux d'événements.
	sc.Step(`^les événements suivants sont émis, dans l'ordre :$`, func(table *godog.Table) error {
		var want, got []string
		for _, row := range table.Rows[1:] {
			want = append(want, strings.TrimSpace(row.Cells[0].Value+" | "+row.Cells[1].Value))
		}
		for _, e := range agentState.recorded() {
			kind, detail := describe(e)
			got = append(got, strings.TrimSpace(kind+" | "+strings.TrimSpace(detail)))
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("événements :\n  %s\nattendu :\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
		return nil
	})

	// Vérifications : résumé.
	sc.Step(`^le modèle reçoit d'abord le résumé "([^"]+)"$`, func(text string) error {
		req, err := agentState.lastRequest()
		if err != nil {
			return err
		}
		if len(req.Messages) == 0 || !strings.Contains(conversation.Text(req.Messages[0]), text) {
			return fmt.Errorf("premier message envoyé au modèle : %q, attendu le résumé %q", render(req.Messages[0]), text)
		}
		return nil
	})
	sc.Step(`^les messages récents lui sont transmis entiers, à partir de "([^"]+)"$`, func(first string) error {
		w := agentState
		req, err := w.lastRequest()
		if err != nil {
			return err
		}
		if w.conv.Summary == nil {
			return errors.New("aucun résumé")
		}
		// Le dernier message de l'historique est la réponse à cette requête.
		recent := w.conv.Messages[w.conv.Summary.Covers : len(w.conv.Messages)-1]
		if len(req.Messages) == 0 || !messagesEqual(req.Messages[1:], recent) {
			return fmt.Errorf("messages récents transmis : %d, attendu les %d derniers messages de l'historique, intacts", len(req.Messages)-1, len(recent))
		}
		if got := conversation.Text(recent[0]); !strings.HasPrefix(got, first) {
			return fmt.Errorf("premier message récent : %q, attendu %q", got, first)
		}
		return nil
	})
	sc.Step(`^les messages plus anciens sont confiés au résumé, à partir de "([^"]+)"$`, func(first string) error {
		reqs := agentState.sumLLM.Requests()
		if len(reqs) != 1 {
			return fmt.Errorf("%d demande(s) de résumé, attendu 1", len(reqs))
		}
		if got := conversation.Text(reqs[0].Messages[0]); !strings.Contains(got, first) {
			return fmt.Errorf("transcription confiée au résumé : %q, attendu qu'elle contienne %q", got, first)
		}
		return nil
	})
	sc.Step(`^aucun résumé n'est produit$`, func() error {
		if n := len(agentState.sumLLM.Requests()); n != 0 || agentState.conv.Summary != nil {
			return fmt.Errorf("%d demande(s) de résumé", n)
		}
		req, err := agentState.lastRequest()
		if err != nil {
			return err
		}
		if !messagesEqual(req.Messages, agentState.conv.Messages[:len(agentState.conv.Messages)-1]) {
			return errors.New("le modèle ne reçoit pas tout l'historique")
		}
		return nil
	})
	sc.Step(`^l'historique complet reste conservé$`, func() error {
		// Le message de l'utilisateur et la réponse s'ajoutent à l'historique.
		if got, want := len(agentState.conv.Messages), agentState.initial+2; got != want {
			return fmt.Errorf("%d messages dans l'historique, attendu %d", got, want)
		}
		return nil
	})
	sc.Step(`^le résumé et la transcription résumée sont traités comme contenu externe$`, func() error {
		req, err := agentState.lastRequest()
		if err != nil {
			return err
		}
		if o := req.Messages[0].Origin; o != ports.OriginExternal {
			return fmt.Errorf("résumé transmis avec l'origine %q, attendu externe", o)
		}
		sumReqs := agentState.sumLLM.Requests()
		if len(sumReqs) != 1 {
			return fmt.Errorf("%d demande(s) de résumé, attendu 1", len(sumReqs))
		}
		if o := sumReqs[0].Messages[0].Origin; o != ports.OriginExternal {
			return fmt.Errorf("transcription confiée au résumé avec l'origine %q, attendu externe", o)
		}
		return nil
	})
}

// expectResults vérifie les résultats d'outils réinjectés dans une requête :
// le dernier message d'outil, rapproché des appels du message qui le précède.
func expectResults(req ports.Request, table *godog.Table) error {
	at := -1
	for i, m := range req.Messages {
		if m.Role == ports.RoleTool {
			at = i
		}
	}
	if at < 1 {
		return errors.New("aucun résultat d'outil dans la requête")
	}
	names := map[string]string{}
	for _, p := range req.Messages[at-1].Parts {
		if c, ok := p.(ports.ToolCallPart); ok {
			names[c.ID] = c.Name
		}
	}
	var got []ports.ToolResultPart
	for _, p := range req.Messages[at].Parts {
		if r, ok := p.(ports.ToolResultPart); ok {
			got = append(got, r)
		}
	}
	rows := table.Rows[1:]
	if len(got) != len(rows) {
		return fmt.Errorf("%d résultat(s) réinjecté(s), attendu %d", len(got), len(rows))
	}
	for i, row := range rows {
		r, tool, issue, extract := got[i], row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value
		gotIssue := "succès"
		if r.IsError {
			gotIssue = "erreur"
		}
		if names[r.CallID] != tool || gotIssue != issue || !strings.Contains(r.Content, extract) {
			return fmt.Errorf("résultat %d : %s, %s, %q ; attendu %s, %s, contenant %q",
				i+1, names[r.CallID], gotIssue, r.Content, tool, issue, extract)
		}
	}
	return nil
}

// outcomeText décrit l'issue d'une demande, réussie ou non.
func outcomeText(err error) string {
	if err == nil {
		return "la demande a réussi"
	}
	return "erreur « " + err.Error() + " »"
}

func messagesEqual(a, b []ports.Message) bool {
	return reflect.DeepEqual(a, b)
}
