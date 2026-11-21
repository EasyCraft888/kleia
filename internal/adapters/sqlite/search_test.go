package sqlite

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func textConv(id, title string, at time.Time, texts ...string) ports.Conversation {
	c := ports.Conversation{ID: ports.ConversationID(id), Title: title, CreatedAt: at, UpdatedAt: at}
	for _, t := range texts {
		c.Messages = append(c.Messages, ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: t}}})
	}
	return c
}

func ids(list []ports.ConversationSummary) []string {
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = string(c.ID)
	}
	return out
}

func TestSearchTitlesAndMessages(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	for _, c := range []ports.Conversation{
		textConv("titre", "Préparation comité", at, "Liste les tâches"),
		textConv("message", "Relances", at, "Envoie le compte-rendu du comité de direction à Claire"),
		textConv("autre", "Vacances", at, "Réserve un hôtel"),
	} {
		if err := s.Save(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	cases := map[string][]string{
		"comité":           {"titre", "message"},
		"COMITE":           {"titre", "message"}, // sans casse ni accents
		"comi":             {"titre", "message"}, // préfixe, au fil de la frappe
		"claire comité":    {"message"},          // tous les mots
		"hôtel":            {"autre"},
		"introuvable":      nil,
		`"comité" OR NEAR`: nil, // syntaxe FTS5 non interprétée
		"tâches":           {"titre"},
	}
	for q, want := range cases {
		got, err := s.Search(ctx, q)
		if err != nil {
			t.Fatalf("%q : %v", q, err)
		}
		if fmt.Sprint(ids(got)) != fmt.Sprint(want) && (len(want) != 0 || len(got) != 0) {
			t.Errorf("%q : %v, attendu %v", q, ids(got), want)
		}
	}
	got, _ := s.Search(ctx, "claire")
	if len(got) != 1 || got[0].Snippet == "" {
		t.Errorf("extrait absent : %+v", got)
	}
}

func TestSearchRanksByRelevance(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	// La plus récente est la moins pertinente.
	for _, c := range []ports.Conversation{
		textConv("faible", "Divers", at.Add(time.Hour), "Un long message qui parle de beaucoup de choses et une seule fois de budget parmi d'autres sujets variés"),
		textConv("forte", "Budget", at, "budget budget"),
	} {
		if err := s.Save(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Search(ctx, "budget")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(ids(got)) != "[forte faible]" {
		t.Fatalf("ordre = %v, attendu [forte faible]", ids(got))
	}
}

func TestSearchFollowsUpdates(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	c := textConv("c", "Ancien titre", at, "Message zèbre")
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Title = "Nouveau titre"
	c.Messages = c.Messages[:0]
	c.Messages = append(c.Messages, textConv("", "", at, "Message girafe").Messages...)
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]int{"ancien": 0, "nouveau": 1, "zèbre": 0, "girafe": 1} {
		got, err := s.Search(ctx, q)
		if err != nil || len(got) != want {
			t.Errorf("%q : %d résultats, %v ; attendu %d", q, len(got), err, want)
		}
	}
}

func TestSearchEmptyQueryLists(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	if err := s.Save(ctx, textConv("c", "Titre", time.Now(), "x")); err != nil {
		t.Fatal(err)
	}
	got, err := s.Search(ctx, "  ")
	if err != nil || len(got) != 1 {
		t.Fatalf("%v, %v", got, err)
	}
}

// Critère d'acceptation : moins de 200 ms sur 10 000 messages.
func TestSearchTenThousandMessagesUnder200ms(t *testing.T) {
	if raceEnabled {
		t.Skip("durée non significative sous le détecteur de concurrence")
	}
	s, _ := openTest(t)
	ctx := context.Background()
	fillMessages(t, s, 200, 50)
	start := time.Now()
	got, err := s.Search(ctx, "facture altis")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("aucun résultat")
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("recherche en %v sur 10 000 messages, attendu moins de 200 ms", elapsed)
	}
}

var vocabulary = []string{"comité", "budget", "facture", "Altis", "Claire", "relance", "réunion", "contrat", "livraison", "prestataire", "planning", "rapport"}

// fillMessages crée convs conversations de perConv messages.
func fillMessages(t testing.TB, s *Store, convs, perConv int) {
	t.Helper()
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range convs {
		c := ports.Conversation{ID: ports.ConversationID(fmt.Sprintf("c%03d", i)), Title: fmt.Sprintf("Conversation %d %s", i, vocabulary[i%len(vocabulary)]), CreatedAt: at, UpdatedAt: at.Add(time.Duration(i) * time.Minute)}
		for j := range perConv {
			text := fmt.Sprintf("Message %d : point sur %s et %s, voir %s avant la %s", j, vocabulary[(i+j)%len(vocabulary)], vocabulary[(i*j+3)%len(vocabulary)], vocabulary[(j+5)%len(vocabulary)], vocabulary[(i+2*j)%len(vocabulary)])
			c.Messages = append(c.Messages, ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: text}}})
		}
		if err := s.Save(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
}

func BenchmarkSearch(b *testing.B) {
	s, _ := openTest(b)
	fillMessages(b, s, 200, 50)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		if _, err := s.Search(ctx, "facture altis"); err != nil {
			b.Fatal(err)
		}
	}
}
