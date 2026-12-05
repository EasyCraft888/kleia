package sqlite

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func textConversation(id, title string, when time.Time, texts ...string) ports.Conversation {
	conversation := ports.Conversation{ID: ports.ConversationID(id), Title: title, CreatedAt: when, UpdatedAt: when}
	for _, text := range texts {
		conversation.Messages = append(conversation.Messages, ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: text}}})
	}
	return conversation
}

func conversationIDs(list []ports.ConversationSummary) []string {
	out := make([]string, len(list))
	for i, summary := range list {
		out[i] = string(summary.ID)
	}
	return out
}

func TestSearchTitlesAndMessages(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	when := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	for _, conversation := range []ports.Conversation{
		textConversation("titre", "Préparation comité", when, "Liste les tâches"),
		textConversation("message", "Relances", when, "Envoie le compte-rendu du comité de direction à Claire"),
		textConversation("autre", "Vacances", when, "Réserve un hôtel"),
	} {
		if err := store.Save(ctx, conversation); err != nil {
			t.Fatal(err)
		}
	}
	cases := map[string][]string{
		"comité":           {"titre", "message"},
		"COMITE":           {"titre", "message"}, // ignoring case and accents
		"comi":             {"titre", "message"}, // prefix, as you type
		"claire comité":    {"message"},          // all the words
		"hôtel":            {"autre"},
		"introuvable":      nil,
		`"comité" OR NEAR`: nil, // FTS5 syntax not interpreted
		"tâches":           {"titre"},
	}
	for query, want := range cases {
		got, err := store.Search(ctx, query)
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		if fmt.Sprint(conversationIDs(got)) != fmt.Sprint(want) && (len(want) != 0 || len(got) != 0) {
			t.Errorf("%q: %v, want %v", query, conversationIDs(got), want)
		}
	}
	got, _ := store.Search(ctx, "claire")
	if len(got) != 1 || got[0].Snippet == "" {
		t.Errorf("excerpt missing: %+v", got)
	}
}

func TestSearchRanksByRelevance(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	when := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	// The most recent is the least relevant.
	for _, conversation := range []ports.Conversation{
		textConversation("faible", "Divers", when.Add(time.Hour), "Un long message qui parle de beaucoup de choses et une seule fois de budget parmi d'autres sujets variés"),
		textConversation("forte", "Budget", when, "budget budget"),
	} {
		if err := store.Save(ctx, conversation); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.Search(ctx, "budget")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(conversationIDs(got)) != "[forte faible]" {
		t.Fatalf("order = %v, want [strong weak]", conversationIDs(got))
	}
}

func TestSearchFollowsUpdates(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	when := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	conversation := textConversation("c", "Ancien titre", when, "Message zèbre")
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	conversation.Messages = conversation.Messages[:0]
	conversation.Messages = append(conversation.Messages, textConversation("", "", when, "Message girafe").Messages...)
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTitle(ctx, conversation.ID, "Nouveau titre"); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{"ancien": 0, "nouveau": 1, "zèbre": 0, "girafe": 1} {
		got, err := store.Search(ctx, query)
		if err != nil || len(got) != want {
			t.Errorf("%q: %d results, %v; want %d", query, len(got), err, want)
		}
	}
}

func TestSearchEmptyQueryLists(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	if err := store.Save(ctx, textConversation("c", "Titre", time.Now(), "x")); err != nil {
		t.Fatal(err)
	}
	got, err := store.Search(ctx, "  ")
	if err != nil || len(got) != 1 {
		t.Fatalf("%v, %v", got, err)
	}
}

// Acceptance criterion: under 200 ms over 10,000 messages.
func TestSearchTenThousandMessagesUnder200ms(t *testing.T) {
	if raceEnabled {
		t.Skip("duration not meaningful under the race detector")
	}
	store, _ := openTest(t)
	ctx := context.Background()
	fillMessages(t, store, 200, 50)
	start := time.Now()
	got, err := store.Search(ctx, "facture altis")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("no result")
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("search took %v over 10,000 messages, want under 200 ms", elapsed)
	}
}

var vocabulary = []string{"comité", "budget", "facture", "Altis", "Claire", "relance", "réunion", "contrat", "livraison", "prestataire", "planning", "rapport"}

// fillMessages creates the given number of conversations, each holding perConversation messages.
func fillMessages(tester testing.TB, store *Store, conversations, perConversation int) {
	tester.Helper()
	ctx := context.Background()
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range conversations {
		conversation := ports.Conversation{ID: ports.ConversationID(fmt.Sprintf("c%03d", i)), Title: fmt.Sprintf("Conversation %d %s", i, vocabulary[i%len(vocabulary)]), CreatedAt: when, UpdatedAt: when.Add(time.Duration(i) * time.Minute)}
		for messageIndex := range perConversation {
			text := fmt.Sprintf("Message %d: point sur %s et %s, voir %s avant la %s", messageIndex, vocabulary[(i+messageIndex)%len(vocabulary)], vocabulary[(i*messageIndex+3)%len(vocabulary)], vocabulary[(messageIndex+5)%len(vocabulary)], vocabulary[(i+2*messageIndex)%len(vocabulary)])
			conversation.Messages = append(conversation.Messages, ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: text}}})
		}
		if err := store.Save(ctx, conversation); err != nil {
			tester.Fatal(err)
		}
	}
}

func BenchmarkSearch(b *testing.B) {
	store, _ := openTest(b)
	fillMessages(b, store, 200, 50)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		if _, err := store.Search(ctx, "facture altis"); err != nil {
			b.Fatal(err)
		}
	}
}
