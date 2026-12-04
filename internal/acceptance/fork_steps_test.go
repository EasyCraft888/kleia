package acceptance_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of forking a conversation (F1-7, ADR 0091).
//
// They run on the conversation settings world (E26-2): the history switch
// over the real SQLite database of a temporary folder and the real
// in-memory store, as the composition root wires them, with the Wails
// conversation service the interface calls on top. The user names the
// answer to fork from by its text, as they see it; the step finds its turn
// the way the interface does, in the transcript of the saved history, and
// forks at the turn's position only where the transcript offers it.

// forkReference is the fixed date of the records these scenarios write.
var forkReference = time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

// forkState is what the fork scenarios add to the conversation settings
// world.
type forkState struct {
	// ids are the conversations of the scenario, by title.
	ids map[string]ports.ConversationID
	// attachments are the blob ids of the attachments, by file name.
	attachments map[string]string
	// turn is the turn the interface asked to fork from.
	turn *wails.ChatMessage
	// forked is what Fork returned: nil once it made a copy.
	forked error
	// events are the events the service sent to the interface.
	events []string
	// released are the attachments a deletion left unused.
	released []string
}

// unsavableSettings is a settings store whose saves fail once err is set.
type unsavableSettings struct {
	ports.ConversationSettingsStore
	err *error
}

func (store unsavableSettings) SetConversationSettings(ctx context.Context, id ports.ConversationID, set ports.ConversationSettings) error {
	if *store.err != nil {
		return *store.err
	}
	return store.ConversationSettingsStore.SetConversationSettings(ctx, id, set) //nolint:wrapcheck // the store's own error
}

// conversationID returns the conversation of the scenario with this title.
func (settingsWorld *convSettingsWorld) conversationID(title string) (ports.ConversationID, error) {
	id, ok := settingsWorld.fork.ids[title]
	if !ok {
		return "", fmt.Errorf("no conversation %q in the scenario", title)
	}
	return id, nil
}

// forkService is the conversation service the interface calls, over the
// history as it stands (it changes when kleia.db is opened again).
func (settingsWorld *convSettingsWorld) forkService() *wails.ConversationService {
	notify := func(event string) { settingsWorld.fork.events = append(settingsWorld.fork.events, event) }
	return wails.WithForker(wails.NewConversationService(settingsWorld.hist, notify), settingsWorld.hist.Fork)
}

// forkTurns is the conversation as the interface shows it.
func (settingsWorld *convSettingsWorld) forkTurns(title string) ([]wails.ChatMessage, error) {
	id, err := settingsWorld.conversationID(title)
	if err != nil {
		return nil, err
	}
	saved, err := settingsWorld.hist.Load(context.Background(), id)
	if err != nil {
		return nil, fmt.Errorf("loading %q: %w", title, err)
	}
	return wails.Transcript(saved.Messages, nil), nil
}

// turnOf finds the turn the point names: `the message "…"`, `the answer
// "…"` or `the failed answer`.
func (settingsWorld *convSettingsWorld) turnOf(title, point string) (wails.ChatMessage, error) {
	turns, err := settingsWorld.forkTurns(title)
	if err != nil {
		return wails.ChatMessage{}, err
	}
	matches := func(wails.ChatMessage) bool { return false }
	switch {
	case point == "the failed answer":
		matches = func(turn wails.ChatMessage) bool { return turn.Failure != nil }
	case strings.HasPrefix(point, `the message "`):
		text := strings.TrimSuffix(strings.TrimPrefix(point, `the message "`), `"`)
		matches = func(turn wails.ChatMessage) bool { return turn.Role == string(ports.RoleUser) && turn.Text == text }
	case strings.HasPrefix(point, `the answer "`):
		text := strings.TrimSuffix(strings.TrimPrefix(point, `the answer "`), `"`)
		matches = func(turn wails.ChatMessage) bool {
			return turn.Role == string(ports.RoleAssistant) && turn.Text == text && turn.Failure == nil
		}
	}
	at := slices.IndexFunc(turns, matches)
	if at < 0 {
		return wails.ChatMessage{}, fmt.Errorf("%q shows no turn for %s", title, point)
	}
	return turns[at], nil
}

// forkAt asks the service to fork the conversation from the turn, and keeps
// the copy under its title. A refusal is the outcome the checks read.
func (settingsWorld *convSettingsWorld) forkAt(title string, turn wails.ChatMessage, copyTitle string) error {
	id, err := settingsWorld.conversationID(title)
	if err != nil {
		return err
	}
	summary, err := settingsWorld.forkService().Fork(context.Background(), string(id), turn.Index, copyTitle)
	settingsWorld.fork.forked = err
	if err == nil {
		settingsWorld.fork.ids[copyTitle] = ports.ConversationID(summary.ID)
	}
	return nil
}

// forkFromAnswer forks from an answer the interface offers to fork from.
func (settingsWorld *convSettingsWorld) forkFromAnswer(title, answer, copyTitle string) error {
	turn, err := settingsWorld.turnOf(title, `the answer "`+answer+`"`)
	if err != nil {
		return err
	}
	if !turn.Forkable {
		return fmt.Errorf("the interface does not offer to fork %q from the answer %q", title, answer)
	}
	return settingsWorld.forkAt(title, turn, copyTitle)
}

// loadFork loads the copy, which the fork must have made.
func (settingsWorld *convSettingsWorld) loadFork(title string) (ports.Conversation, error) {
	if settingsWorld.fork.forked != nil {
		return ports.Conversation{}, fmt.Errorf("the fork failed: %w", settingsWorld.fork.forked)
	}
	id, err := settingsWorld.conversationID(title)
	if err != nil {
		return ports.Conversation{}, err
	}
	copied, err := settingsWorld.hist.Load(context.Background(), id)
	if err != nil {
		return ports.Conversation{}, fmt.Errorf("opening the fork %q: %w", title, err)
	}
	return copied, nil
}

// update loads a conversation of the scenario, changes it and saves it.
func (settingsWorld *convSettingsWorld) update(title string, change func(*ports.Conversation)) error {
	id, err := settingsWorld.conversationID(title)
	if err != nil {
		return err
	}
	ctx := context.Background()
	saved, err := settingsWorld.hist.Load(ctx, id)
	if err != nil {
		return err
	}
	change(&saved)
	return settingsWorld.hist.Save(ctx, saved)
}

// blobID is the id of an attachment: the SHA-256 of its name stands for the
// one of its content.
func blobID(name string) string {
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:])
}

// forkHistory builds the messages of a table with the columns author
// (user, assistant, tool, untrusted tool, failure), content and, optional,
// tool call (on an assistant message) and attachment (on a user message).
// It reports whether an untrusted result contaminates the conversation.
func forkHistory(table *godog.Table, attachments map[string]string) ([]ports.Message, bool, error) {
	rows, err := tableRows(table)
	if err != nil {
		return nil, false, err
	}
	var (
		messages     []ports.Message
		lastCall     string
		contaminated bool
	)
	for position, row := range rows {
		content := row["content"]
		switch row["author"] {
		case "user":
			var parts []ports.Part
			if name := row["attachment"]; name != "" {
				attachments[name] = blobID(name)
				parts = append(parts, ports.AttachmentPart{ID: attachments[name], Name: name, MediaType: "application/pdf", Size: 2048, Kind: ports.AttachmentPDF})
			}
			messages = append(messages, conversation.UserMessage(content, parts...))
		case "assistant":
			var parts []ports.Part
			if content != "" {
				parts = append(parts, ports.TextPart{Text: content})
			}
			if tool := row["tool call"]; tool != "" {
				lastCall = "call-" + strconv.Itoa(position)
				parts = append(parts, ports.ToolCallPart{ID: lastCall, Name: tool, Args: []byte("{}")})
			}
			messages = append(messages, ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: parts})
		case "tool", "untrusted tool":
			untrusted := row["author"] == "untrusted tool"
			contaminated = contaminated || untrusted
			messages = append(messages, conversation.ToolMessage([]ports.ToolResultPart{{CallID: lastCall, Content: content, Untrusted: untrusted}}))
		case "failure":
			messages = append(messages, conversation.FailureMessage(ports.TurnFailurePart{Code: content}))
		default:
			return nil, false, fmt.Errorf("unknown author %q", row["author"])
		}
	}
	return messages, contaminated, nil
}

// storedRow is a stored message as a row of author | content.
func storedRow(message ports.Message) [2]string {
	if failure, failed := conversation.FailureOf(message); failed {
		return [2]string{"failure", failure.Code}
	}
	if message.Role == ports.RoleTool {
		var results []string
		for _, part := range message.Parts {
			if result, ok := part.(ports.ToolResultPart); ok {
				results = append(results, result.Content)
			}
		}
		return [2]string{"tool", strings.Join(results, " | ")}
	}
	return [2]string{string(message.Role), conversation.Text(message)}
}

// forkSettings reads a table of setting | value: rules ("pattern level,
// …"), trusted when contaminated (tool names, comma separated),
// instructions, search scope.
func forkSettings(table *godog.Table) (ports.ConversationSettings, error) {
	rows, err := tableRows(table)
	if err != nil {
		return ports.ConversationSettings{}, err
	}
	var set ports.ConversationSettings
	for _, row := range rows {
		value := row["value"]
		switch row["setting"] {
		case "rules":
			for _, rule := range strings.Split(value, ", ") {
				pattern, level, ok := strings.Cut(rule, " ")
				if !ok {
					return set, fmt.Errorf("rule %q is not \"pattern level\"", rule)
				}
				set.Permissions = append(set.Permissions, ports.PermissionRule{Pattern: pattern, Level: ports.PermissionLevel(level)})
			}
		case "trusted when contaminated":
			for _, tool := range strings.Split(value, ", ") {
				set.ContaminatedGrants = append(set.ContaminatedGrants, ports.Grant{Tool: tool})
			}
		case "instructions":
			set.Instructions = value
		case "search scope":
			set.Scope = value
		default:
			return set, fmt.Errorf("unknown setting %q", row["setting"])
		}
	}
	return set, nil
}

// listedTitles are the titles of the conversation list, sorted.
func (settingsWorld *convSettingsWorld) listedTitles() ([]string, error) {
	listed, err := settingsWorld.forkService().List(context.Background())
	if err != nil {
		return nil, err
	}
	titles := make([]string, 0, len(listed))
	for _, summary := range listed {
		titles = append(titles, summary.Title)
	}
	slices.Sort(titles)
	return titles, nil
}

func (settingsWorld *convSettingsWorld) listHolds(want ...string) error {
	titles, err := settingsWorld.listedTitles()
	if err != nil {
		return err
	}
	slices.Sort(want)
	if !slices.Equal(titles, want) {
		return fmt.Errorf("the conversation list holds %q, expected %q", titles, want)
	}
	return nil
}

// initFork registers the fork steps on the conversation settings world.
func initFork(sc *godog.ScenarioContext, with convSettingsStep) {
	initForkGiven(sc, with)
	initForkWhen(sc, with)
	initForkThen(sc, with)
	initForkThenShared(sc, with)
}

func initForkGiven(sc *godog.ScenarioContext, with convSettingsStep) {
	step(sc, `^the conversation "([^"]+)" holds:$`, func(title string, table *godog.Table) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			messages, contaminated, err := forkHistory(table, settingsWorld.fork.attachments)
			if err != nil {
				return err
			}
			ctx := context.Background()
			id, err := settingsWorld.hist.Open(ctx)
			if err != nil {
				return err
			}
			opened, err := settingsWorld.hist.Load(ctx, id)
			if err != nil {
				return err
			}
			opened.Title, opened.Messages, opened.Contaminated = title, messages, contaminated
			opened.CreatedAt, opened.UpdatedAt = forkReference, forkReference
			settingsWorld.fork.ids[title] = id
			return settingsWorld.hist.Save(ctx, opened)
		})
	})
	step(sc, `^"([^"]+)" talks to the model "([^"]+)" of "([^"]+)"$`, func(title, model, provider string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			return settingsWorld.update(title, func(saved *ports.Conversation) { saved.Provider, saved.Model = provider, model })
		})
	})
	step(sc, `^"([^"]+)" has a summary of its first (\d+) messages$`, func(title string, covered int) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			return settingsWorld.update(title, func(saved *ports.Conversation) {
				saved.Summary = &ports.Summary{Text: fmt.Sprintf("The first %d messages.", covered), Covers: covered, CreatedAt: forkReference}
			})
		})
	})
	step(sc, `^"([^"]+)" has its own settings:$`, func(title string, table *godog.Table) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			set, err := forkSettings(table)
			if err != nil {
				return err
			}
			id, err := settingsWorld.conversationID(title)
			if err != nil {
				return err
			}
			return settingsWorld.hist.Settings().SetConversationSettings(context.Background(), id, set)
		})
	})
	step(sc, `^"([^"]+)" was forked from the answer "([^"]+)" as "([^"]+)"$`, func(title, answer, copyTitle string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			if err := settingsWorld.forkFromAnswer(title, answer, copyTitle); err != nil {
				return err
			}
			if settingsWorld.fork.forked != nil {
				return fmt.Errorf("the fork failed: %w", settingsWorld.fork.forked)
			}
			return nil
		})
	})
	step(sc, `^the assistant wrote the page "([^"]+)" in "([^"]+)"$`, func(name, title string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			id, err := settingsWorld.conversationID(title)
			if err != nil {
				return err
			}
			return settingsWorld.db.SaveArtifact(context.Background(), ports.Artifact{
				ID: "artifact-" + name, Path: filepath.Join(settingsWorld.dir, "artifacts", name), Kind: ports.ArtifactPage,
				Conversation: id, Hash: blobID(name), CreatedAt: forkReference, UpdatedAt: forkReference,
			})
		})
	})
	step(sc, `^the scratchpad of "([^"]+)" holds "([^"]*)"$`, func(title, content string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			id, err := settingsWorld.conversationID(title)
			if err != nil {
				return err
			}
			_, err = settingsWorld.db.SetScratchpad(context.Background(), id, content, forkReference)
			return err
		})
	})
	step(sc, `^the user is in incognito$`, func() error {
		return with(func(settingsWorld *convSettingsWorld) error { return settingsWorld.hist.Activate(context.Background()) })
	})
	step(sc, `^the settings of the conversations cannot be saved$`, func() error {
		return with(func(settingsWorld *convSettingsWorld) error {
			settingsWorld.settingsErr = errors.New("disk I/O error")
			return nil
		})
	})
}

func initForkWhen(sc *godog.ScenarioContext, with convSettingsStep) {
	step(sc, `^the user forks "([^"]+)" from the answer "([^"]+)" as "([^"]+)"$`, func(title, answer, copyTitle string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			return settingsWorld.forkFromAnswer(title, answer, copyTitle)
		})
	})
	step(sc, `^the interface asks to fork "([^"]+)" from (the message "[^"]+"|the answer "[^"]+"|the failed answer)$`, func(title, point string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			turn, err := settingsWorld.turnOf(title, point)
			if err != nil {
				return err
			}
			settingsWorld.fork.turn = &turn
			return settingsWorld.forkAt(title, turn, title+" (fork)")
		})
	})
	step(sc, `^the user changes the instructions of "([^"]+)" to "([^"]*)"$`, func(title, text string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			id, err := settingsWorld.conversationID(title)
			if err != nil {
				return err
			}
			ctx := context.Background()
			set, _, err := settingsWorld.hist.Settings().ConversationSettings(ctx, id)
			if err != nil {
				return err
			}
			set.Instructions = text
			return settingsWorld.hist.Settings().SetConversationSettings(ctx, id, set)
		})
	})
	step(sc, `^the user deletes "([^"]+)"$`, func(title string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			id, err := settingsWorld.conversationID(title)
			if err != nil {
				return err
			}
			// What the remover of the composition root deletes the blobs of.
			settingsWorld.fork.released, err = settingsWorld.hist.Delete(context.Background(), id)
			return err
		})
	})
}

func initForkThen(sc *godog.ScenarioContext, with convSettingsStep) {
	step(sc, `^the fork "([^"]+)" holds, in order:$`, func(title string, table *godog.Table) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			copied, err := settingsWorld.loadFork(title)
			if err != nil {
				return err
			}
			rows, err := tableRows(table)
			if err != nil {
				return err
			}
			want := make([][2]string, 0, len(rows))
			for _, row := range rows {
				want = append(want, [2]string{row["author"], row["content"]})
			}
			got := make([][2]string, 0, len(copied.Messages))
			for _, message := range copied.Messages {
				got = append(got, storedRow(message))
			}
			if !slices.Equal(got, want) || copied.Title != title {
				return fmt.Errorf("the fork %q holds %q, expected %q", copied.Title, got, want)
			}
			return nil
		})
	})
	step(sc, `^the fork "([^"]+)" holds (\d+) messages$`, func(title string, count int) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			copied, err := settingsWorld.loadFork(title)
			if err != nil {
				return err
			}
			if len(copied.Messages) != count {
				return fmt.Errorf("the fork holds %d messages, expected %d", len(copied.Messages), count)
			}
			return nil
		})
	})
	step(sc, `^the fork "([^"]+)" talks to the model "([^"]+)" of "([^"]+)"$`, func(title, model, provider string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			copied, err := settingsWorld.loadFork(title)
			if err != nil {
				return err
			}
			if copied.Provider != provider || copied.Model != model {
				return fmt.Errorf("the fork talks to %q of %q", copied.Model, copied.Provider)
			}
			return nil
		})
	})
	step(sc, `^the fork "([^"]+)" is contaminated$`, func(title string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			copied, err := settingsWorld.loadFork(title)
			if err != nil {
				return err
			}
			if !copied.Contaminated {
				return errors.New("the fork is not contaminated")
			}
			return nil
		})
	})
	step(sc, `^the fork "([^"]+)" is incognito$`, func(title string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			copied, err := settingsWorld.loadFork(title)
			if err != nil {
				return err
			}
			if !copied.Incognito || !settingsWorld.hist.IsIncognito(copied.ID) {
				return fmt.Errorf("the fork is not incognito: flag %v, held in memory %v", copied.Incognito, settingsWorld.hist.IsIncognito(copied.ID))
			}
			return nil
		})
	})
	step(sc, `^the fork "([^"]+)" has its own settings:$`, func(title string, table *godog.Table) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			copied, err := settingsWorld.loadFork(title)
			if err != nil {
				return err
			}
			want, err := forkSettings(table)
			if err != nil {
				return err
			}
			set, found, err := settingsWorld.hist.Settings().ConversationSettings(context.Background(), copied.ID)
			if err != nil || !found || !reflect.DeepEqual(set, want) {
				return fmt.Errorf("the fork's settings are %+v, found %v, expected %+v: %w", set, found, want, err)
			}
			return nil
		})
	})
	step(sc, `^the fork "([^"]+)" (keeps the summary of its first (\d+) messages|has no summary)$`, func(title, outcome, covered string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			copied, err := settingsWorld.loadFork(title)
			if err != nil {
				return err
			}
			if outcome == "has no summary" {
				if copied.Summary != nil {
					return fmt.Errorf("the fork keeps the summary %+v", *copied.Summary)
				}
				return nil
			}
			count, err := strconv.Atoi(covered)
			if err != nil {
				return err
			}
			if copied.Summary == nil || copied.Summary.Covers != count || copied.Summary.Text != fmt.Sprintf("The first %d messages.", count) {
				return fmt.Errorf("the fork's summary is %+v, expected the one of its first %d messages", copied.Summary, count)
			}
			return nil
		})
	})
	step(sc, `^the fork "([^"]+)" has no scratchpad$`, func(title string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			copied, err := settingsWorld.loadFork(title)
			if err != nil {
				return err
			}
			scratchpad, err := settingsWorld.db.Scratchpad(context.Background(), copied.ID)
			if err != nil || scratchpad.Content != "" {
				return fmt.Errorf("the fork's scratchpad holds %q: %w", scratchpad.Content, err)
			}
			return nil
		})
	})
	step(sc, `^the fork "([^"]+)" carries the attachment "([^"]+)" of "([^"]+)", under the same id$`, func(title, name, _ string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			copied, err := settingsWorld.loadFork(title)
			if err != nil {
				return err
			}
			for _, message := range copied.Messages {
				for _, part := range message.Parts {
					if attachment, ok := part.(ports.AttachmentPart); ok && attachment.Name == name {
						if attachment.ID != settingsWorld.fork.attachments[name] {
							return fmt.Errorf("the fork's %q is the blob %s, expected %s", name, attachment.ID, settingsWorld.fork.attachments[name])
						}
						return nil
					}
				}
			}
			return fmt.Errorf("the fork carries no attachment %q", name)
		})
	})
}

// initForkThenShared checks the original, the list and what the fork shares.
func initForkThenShared(sc *godog.ScenarioContext, with convSettingsStep) {
	step(sc, `^the conversation list holds "([^"]+)" and "([^"]+)"$`, func(first, second string) error {
		return with(func(settingsWorld *convSettingsWorld) error { return settingsWorld.listHolds(first, second) })
	})
	step(sc, `^the conversation list holds only "([^"]+)"$`, func(title string) error {
		return with(func(settingsWorld *convSettingsWorld) error { return settingsWorld.listHolds(title) })
	})
	step(sc, `^the conversation list holds nothing$`, func() error {
		return with(func(settingsWorld *convSettingsWorld) error { return settingsWorld.listHolds() })
	})
	step(sc, `^the interface was told that the conversation list changed$`, func() error {
		return with(func(settingsWorld *convSettingsWorld) error {
			if !slices.Contains(settingsWorld.fork.events, wails.ConversationsChangedEvent) {
				return fmt.Errorf("events sent: %q", settingsWorld.fork.events)
			}
			return nil
		})
	})
	step(sc, `^"([^"]+)" still holds its (\d+) messages$`, func(title string, count int) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			id, err := settingsWorld.conversationID(title)
			if err != nil {
				return err
			}
			original, err := settingsWorld.hist.Load(context.Background(), id)
			if err != nil || len(original.Messages) != count || original.Title != title {
				return fmt.Errorf("%q holds %d messages under the title %q: %w", title, len(original.Messages), original.Title, err)
			}
			return nil
		})
	})
	step(sc, `^once kleia\.db is opened again, the fork "([^"]+)" still holds (\d+) messages$`, func(title string, count int) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			if err := settingsWorld.db.Close(); err != nil {
				return err
			}
			if err := settingsWorld.start(); err != nil {
				return err
			}
			copied, err := settingsWorld.loadFork(title)
			if err != nil {
				return err
			}
			if len(copied.Messages) != count {
				return fmt.Errorf("reopened, the fork holds %d messages, expected %d", len(copied.Messages), count)
			}
			return nil
		})
	})
	step(sc, `^the interface offers no fork there$`, func() error {
		return with(func(settingsWorld *convSettingsWorld) error {
			if turn := settingsWorld.fork.turn; turn == nil || turn.Forkable {
				return fmt.Errorf("the turn %+v offers a fork", turn)
			}
			return nil
		})
	})
	step(sc, `^the fork is refused with the error code "([^"]+)"$`, func(code string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			coded := wails.Classify(settingsWorld.fork.forked)
			if coded == nil {
				return fmt.Errorf("the fork succeeded, expected a refusal with the code %s", code)
			}
			if string(coded.Code) != code {
				return fmt.Errorf("the fork was refused with %s, expected %s", coded.Code, code)
			}
			return nil
		})
	})
	step(sc, `^the fork fails$`, func() error {
		return with(func(settingsWorld *convSettingsWorld) error {
			if settingsWorld.fork.forked == nil {
				return errors.New("the fork succeeded")
			}
			return nil
		})
	})
	step(sc, `^the scratchpad of "([^"]+)" still holds "([^"]*)"$`, func(title, content string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			id, err := settingsWorld.conversationID(title)
			if err != nil {
				return err
			}
			scratchpad, err := settingsWorld.db.Scratchpad(context.Background(), id)
			if err != nil || scratchpad.Content != content {
				return fmt.Errorf("the scratchpad of %q holds %q: %w", title, scratchpad.Content, err)
			}
			return nil
		})
	})
	step(sc, `^the page "([^"]+)" has a single record, still the one of "([^"]+)"$`, func(name, title string) error {
		return with(func(settingsWorld *convSettingsWorld) error {
			id, err := settingsWorld.conversationID(title)
			if err != nil {
				return err
			}
			return settingsWorld.singleArtifactRecord(filepath.Join(settingsWorld.dir, "artifacts", name), id)
		})
	})
	step(sc, `^no attachment is left unused$`, func() error {
		return with(func(settingsWorld *convSettingsWorld) error {
			if len(settingsWorld.fork.released) > 0 {
				return fmt.Errorf("the deletion left %q unused", settingsWorld.fork.released)
			}
			return nil
		})
	})
	step(sc, `^kleia\.db holds no conversation$`, func() error {
		return with(func(settingsWorld *convSettingsWorld) error {
			listed, err := settingsWorld.db.List(context.Background())
			if err != nil || len(listed) > 0 {
				return fmt.Errorf("kleia.db holds %+v: %w", listed, err)
			}
			return nil
		})
	})
}

// singleArtifactRecord reads kleia.db straight from the file: one record
// names the path, and it belongs to the conversation.
func (settingsWorld *convSettingsWorld) singleArtifactRecord(path string, owner ports.ConversationID) error {
	ctx := context.Background()
	database, err := sql.Open("sqlite", "file:"+filepath.Join(settingsWorld.dir, "kleia.db"))
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	rows, err := database.QueryContext(ctx, `SELECT conversation_id FROM artifacts WHERE path = ?`, path)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var owners []string
	for rows.Next() {
		var conversationID string
		if err := rows.Scan(&conversationID); err != nil {
			return err
		}
		owners = append(owners, conversationID)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !slices.Equal(owners, []string{string(owner)}) {
		return fmt.Errorf("the records of %s belong to %q, expected only %s", path, owners, owner)
	}
	return nil
}
