package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/attachmentfs"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// scheduleModels is the model configuration of the scheduled turns: one
// scripted model, the default one, or none at all when the scenario says
// no model is configured (read at each turn).
type scheduleModels struct {
	llm  ports.LLM
	none *bool
}

func (m scheduleModels) LLM(string, string) (ports.LLM, error) {
	if *m.none {
		return nil, errors.New("no model configured")
	}
	return m.llm, nil
}

func (m scheduleModels) Available() []session.ModelInfo {
	if *m.none {
		return nil
	}
	return fixedModels{}.Available()
}

func (scheduleModels) Discover(context.Context, session.Model) {}

func (m scheduleModels) Default() (session.Model, bool) {
	if *m.none {
		return session.Model{}, false
	}
	return fixedModels{}.Default()
}

// scheduleNotes is the notifier of the schedule service in these
// scenarios: the interface's notification centre of the moment, and the
// world's log the steps of E22-1 read.
type scheduleNotes struct {
	log    ports.Notifier
	center func() *wails.NotificationCenter
}

func (n scheduleNotes) Notify(ctx context.Context, note ports.Notification) error {
	_ = n.log.Notify(ctx, note)
	return wails.Feed(n.center()).Notify(ctx, note) //nolint:wrapcheck // the centre's own error
}

// scheduledTurns is the application around the worker of E22-4: the real
// conversations database next to schedules.db, the real session manager,
// the real security core asking through the interface's approval service,
// and a scripted model. A quit rebuilds all of it on the same files; the
// managers of earlier runs are kept to be torn down.
type scheduledTurns struct {
	dirs      appdirs.Dirs
	db        *sqlite.Store
	keeper    *attachment.Keeper
	llm       *llmtest.LLM
	none      bool
	handlers  []*commandtest.Handler
	journal   *commandtest.Journal
	center    *wails.NotificationCenter
	approvals *wails.ApprovalService
	core      *command.Core
	tools     *registry.Registry
	manager   *session.Manager
	managers  []*session.Manager
	convs     []ports.ConversationID
	userTurn  <-chan error
	asked     int           // requests the model had received when the dialog showed
	handed    chan struct{} // a turn's outcome reached the worker's watcher
}

// handoff is the runner of the scenarios: the session manager, whose turn
// outcome is handed to the worker's watcher on an unbuffered channel, so a
// step knows when the watcher has it.
type handoff struct {
	next   schedule.Runner
	handed chan<- struct{}
}

// Start implements schedule.Runner.
func (h handoff) Start(ctx context.Context, id ports.ConversationID, text string, refs ...ports.AttachmentRef) (<-chan error, error) {
	done, err := h.next.Start(ctx, id, text, refs...)
	if err != nil || done == nil {
		return done, err //nolint:wrapcheck // the manager's own refusal, classified by the worker
	}
	out := make(chan error)
	go func() {
		defer close(out)
		if e, ok := <-done; ok {
			out <- e
			select {
			case h.handed <- struct{}{}:
			default:
			}
		}
	}()
	return out, nil
}

// open opens the conversations database and builds the services, as at
// application start.
func (t *scheduledTurns) open(w *schedulesWorld) error {
	ctx := context.Background()
	db, err := openStore(ctx, t.dirs.Database)
	if err != nil {
		return err
	}
	blobs := attachmentfs.New(t.dirs.Attachments)
	t.center = wails.NewNotificationCenter(nil, nil, func() ports.Settings { return ports.Settings{} })
	t.approvals = wails.NewApprovalService(wails.Feed(t.center))
	rules, err := policy.New(nil)
	if err != nil {
		_ = db.Close()
		return err
	}
	core, err := command.NewCore(command.Deps{Policy: rules, Approver: wails.ApprovalPort(t.approvals), Journal: t.journal})
	if err != nil {
		_ = db.Close()
		return err
	}
	tools := registry.New()
	for _, h := range t.handlers {
		cmd, err := core.Wrap(h)
		if err != nil {
			_ = db.Close()
			return err
		}
		if err := tools.Register(cmd); err != nil {
			_ = db.Close()
			return err
		}
	}
	t.keeper = attachment.NewKeeper(db, blobs, nil, onConversationDeleted(func() *schedule.Service { return w.svc }))
	m, err := session.New(session.Deps{
		Store: db, Models: scheduleModels{llm: t.llm, none: &t.none}, Tools: tools,
		Attachments: t.keeper, Blobs: blobs, System: "You are Kleia.",
	})
	if err != nil {
		_ = db.Close()
		return err
	}
	t.db, t.manager, t.core, t.tools = db, m, core, tools
	t.managers = append(t.managers, m)
	return nil
}

// setup builds the application once, and has the schedule service built
// on it: its runner is the session manager, its notifier the centre.
func (t *scheduledTurns) setup(w *schedulesWorld) error {
	if t.manager != nil {
		return nil
	}
	t.dirs = appdirs.In(filepath.Join(w.root, appdirs.Name))
	t.llm = llmtest.New()
	t.handed = make(chan struct{}, 8)
	t.journal = &commandtest.Journal{Log: &commandtest.Log{}}
	if err := t.open(w); err != nil {
		return err
	}
	w.wire = append(w.wire, func(d *schedule.Deps) {
		withScheduleRunner(d, t.manager)
		d.Runner = handoff{next: d.Runner, handed: t.handed}
		d.Notifier = scheduleNotes{log: d.Notifier, center: func() *wails.NotificationCenter { return t.center }}
	})
	return nil
}

// tool is the confirm-level tool of a scenario: no rule of the user's
// covers it, so the security core asks.
func (t *scheduledTurns) tool(name string) (*commandtest.Handler, error) {
	for _, h := range t.handlers {
		if h.Name == name {
			return h, nil
		}
	}
	return nil, fmt.Errorf("no tool %q in the scenario", name)
}

func (t *scheduledTurns) load(conv string) (ports.Conversation, error) {
	c, err := t.db.Load(context.Background(), ports.ConversationID(conv))
	if err != nil {
		return ports.Conversation{}, err
	}
	return c, nil
}

// teardown stops the turns still running, in every manager built, then
// closes the conversations database.
func (t *scheduledTurns) teardown() {
	for _, m := range t.managers {
		for _, id := range t.convs {
			m.Cancel(id)
		}
	}
	_ = scheduleSoon(func() bool {
		for _, m := range t.managers {
			for _, id := range t.convs {
				if m.Running(id) {
					return false
				}
			}
		}
		return true
	})
	if t.db != nil {
		_ = t.db.Close()
	}
}

// texts lists the text of the messages of a role, oldest first.
func texts(c ports.Conversation, role ports.Role) []string {
	var out []string
	for _, msg := range c.Messages {
		if msg.Role != role {
			continue
		}
		for _, p := range msg.Parts {
			if tp, ok := p.(ports.TextPart); ok && tp.Text != "" {
				out = append(out, tp.Text)
			}
		}
	}
	return out
}

// userOrigins lists the origin of every user message.
func userOrigins(c ports.Conversation) []ports.Origin {
	var out []ports.Origin
	for _, msg := range c.Messages {
		if msg.Role == ports.RoleUser {
			out = append(out, msg.Origin)
		}
	}
	return out
}

// jobRow is a job of a schedule as the database holds it.
type jobRow struct {
	state     string
	notBefore int64
}

func (w *schedulesWorld) jobRows(id ports.ScheduleID) ([]jobRow, error) {
	db, rows, err := w.query(`SELECT state, not_before FROM jobs WHERE schedule = ? ORDER BY id`, string(id))
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	defer func() { _ = rows.Close() }()
	var out []jobRow
	for rows.Next() {
		var r jobRow
		if err := rows.Scan(&r.state, &r.notBefore); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// openJobs counts the jobs still queued or running, of every schedule.
func (w *schedulesWorld) openJobs() (int, error) {
	db, rows, err := w.query(`SELECT count(*) FROM jobs WHERE state IN ('queued', 'running')`)
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	defer func() { _ = rows.Close() }()
	n := 0
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return 0, err
		}
	}
	return n, rows.Err()
}

// initScheduledTurns holds the steps of the scheduled agent job (E22-4);
// the world is the one of initSchedules, its service and its database.
func initScheduledTurns(sc *godog.ScenarioContext, world func() *schedulesWorld) {
	var t *scheduledTurns
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		t = &scheduledTurns{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		t.teardown()
		return ctx, nil
	})

	step(sc, `^the user has the conversation "([^"]+)"$`, func(conv string) error {
		if err := t.setup(world()); err != nil {
			return err
		}
		now := time.Now()
		id := ports.ConversationID(conv)
		t.convs = append(t.convs, id)
		return t.db.Save(context.Background(), ports.Conversation{ID: id, CreatedAt: now, UpdatedAt: now})
	})
	step(sc, `^the model will answer "([^"]*)"$`, func(text string) { t.llm.Push(llmtest.Text(text)) })
	step(sc, `^the model will keep answering until stopped$`, func() { t.llm.Push(llmtest.Hang()) })
	step(sc, `^the model will ask to run "([^"]+)", which needs the user's confirmation$`, func(name string) error {
		h := commandtest.NewHandler(name)
		h.Impact = command.SideEffect
		t.handlers = append(t.handlers, h)
		cmd, err := t.core.Wrap(h)
		if err != nil {
			return err
		}
		if err := t.tools.Register(cmd); err != nil {
			return err
		}
		t.llm.Push(llmtest.Calls("", llmtest.Call("t1", name, `{}`)), llmtest.Text("Done."))
		return nil
	})
	step(sc, `^no model is configured$`, func() { t.none = true })
	step(sc, `^the user's own turn "([^"]+)" is still running in the conversation "([^"]+)"$`, func(text, conv string) error {
		t.llm.Push(llmtest.Hang())
		done, err := t.manager.Start(context.Background(), ports.ConversationID(conv), text)
		if err != nil {
			return err
		}
		t.userTurn = done
		if scheduleSoon(func() bool { return len(t.llm.Requests()) == 1 && t.manager.Running(ports.ConversationID(conv)) }) != nil {
			return errors.New("the user's turn did not reach the model")
		}
		return nil
	})

	step(sc, `^the conversation "([^"]+)" holds the user's message "([^"]+)", then the answer "([^"]+)"$`,
		func(conv, text, answer string) error {
			var c ports.Conversation
			var err error
			if scheduleSoon(func() bool {
				c, err = t.load(conv)
				return err == nil && slices.Equal(texts(c, ports.RoleUser), []string{text}) &&
					slices.Equal(texts(c, ports.RoleAssistant), []string{answer})
			}) != nil {
				return fmt.Errorf("conversation %s: user %q, assistant %q (%w); want %q then %q",
					conv, texts(c, ports.RoleUser), texts(c, ports.RoleAssistant), err, text, answer)
			}
			// Sent as if the user had typed it.
			if got := userOrigins(c); !slices.Equal(got, []ports.Origin{ports.OriginUser}) {
				return fmt.Errorf("origins of the user messages: %v, want [%s]", got, ports.OriginUser)
			}
			return nil
		})
	step(sc, `^within 30 seconds the user is told that the schedule "([^"]+)" finished, in the conversation "([^"]+)"$`,
		func(text, conv string) error {
			w := world()
			id, err := w.id(text)
			if err != nil {
				return err
			}
			if w.within(func() bool { return len(w.notifiedFor(scheduleFinished, id)) > 0 }) != nil {
				return fmt.Errorf("no %s for %q; notifications: %+v", scheduleFinished, text, w.notes.list())
			}
			finished := w.notifiedFor(scheduleFinished, id)
			if len(finished) != 1 {
				return fmt.Errorf("%d %s for %q, want 1", len(finished), scheduleFinished, text)
			}
			if err := sameNote(finished[0], ports.Notification{
				Source: scheduleSource, Code: scheduleFinished,
				Params: map[string]string{"schedule": string(id)},
				Target: ports.NotificationTarget{Conversation: ports.ConversationID(conv)},
			}); err != nil {
				return err
			}
			if failed := w.notifiedFor(ports.NotifyScheduleFailed, id); len(failed) != 0 {
				return fmt.Errorf("the schedule %q was also reported failed: %+v", text, failed)
			}
			// The centre: no text, and a click opens the conversation.
			for _, e := range noErr(t.center.List()) {
				if e.Code == scheduleFinished {
					if e.Conversation != conv || e.View != "" || !maps.Equal(e.Params, map[string]string{"schedule": string(id)}) {
						return fmt.Errorf("centre entry %+v, want the conversation %s and only the schedule", e, conv)
					}
					return nil
				}
			}
			return fmt.Errorf("the centre lists no %s: %+v", scheduleFinished, noErr(t.center.List()))
		})
	step(sc, `^the conversation "([^"]+)" is still clean$`, func(conv string) error {
		c, err := t.load(conv)
		if err != nil {
			return err
		}
		if c.Contaminated {
			return fmt.Errorf("the conversation %s is tainted", conv)
		}
		return nil
	})

	step(sc, `^the job of "([^"]+)" is back in the queue, not before (\d\d:\d\d)$`, func(text, hhmm string) error {
		w := world()
		id, err := w.id(text)
		if err != nil {
			return err
		}
		at, err := w.at(hhmm)
		if err != nil {
			return err
		}
		want := jobRow{state: "queued", notBefore: at.UnixNano()}
		var rows []jobRow
		if scheduleSoon(func() bool {
			rows, err = w.jobRows(id)
			return err == nil && len(rows) == 1 && rows[0] == want
		}) != nil {
			return fmt.Errorf("jobs of %q: %+v (%w), want one queued not before %s", text, rows, err, hhmm)
		}
		return nil
	})
	step(sc, `^the model received only the request of the user's own turn$`, func() error {
		// No wait: the job was seen back in the queue or failed, so its turn
		// was refused or never started, and nothing is left to claim.
		if n := len(t.llm.Requests()); n != 1 {
			return fmt.Errorf("the model received %d requests, want only the user's", n)
		}
		return nil
	})
	step(sc, `^once the user stops their own turn, the conversation "([^"]+)" holds only their message "([^"]+)"$`,
		func(conv, text string) error {
			if !t.manager.Cancel(ports.ConversationID(conv)) {
				return fmt.Errorf("no turn was running in %s", conv)
			}
			select {
			case err := <-t.userTurn:
				if !errors.Is(err, context.Canceled) {
					return fmt.Errorf("the user's turn ended with %w, want it stopped", err)
				}
			case <-time.After(5 * time.Second):
				return errors.New("the user's turn did not end")
			}
			c, err := t.load(conv)
			if err != nil {
				return err
			}
			if got := texts(c, ports.RoleUser); !slices.Equal(got, []string{text}) {
				return fmt.Errorf("user messages of %s: %q, want only %q", conv, got, text)
			}
			return nil
		})

	step(sc, `^the user is asked in the conversation "([^"]+)" to confirm "([^"]+)" in the chat dialog$`,
		func(conv, tool string) error {
			var pending []wails.PendingApproval
			if scheduleSoon(func() bool {
				pending = noErr(t.approvals.Pending())
				return len(pending) == 1
			}) != nil {
				return fmt.Errorf("%d pending validations, want 1: %+v", len(pending), pending)
			}
			if p := pending[0]; p.Tool != tool || p.Conversation != conv {
				return fmt.Errorf("pending validation %+v, want %s in %s", p, tool, conv)
			}
			n := 0
			for _, e := range noErr(t.center.List()) {
				if e.Code == ports.NotifyValidationPending {
					n++
					if e.Conversation != conv || e.Params["tool"] != tool {
						return fmt.Errorf("centre entry %+v, want %s in %s", e, tool, conv)
					}
				}
			}
			if n != 1 {
				return fmt.Errorf("%d %s in the centre, want 1", n, ports.NotifyValidationPending)
			}
			t.asked = len(t.llm.Requests())
			return nil
		})
	step(sc, `^Kleia quits and starts again at (\d\d:\d\d)$`, func(hhmm string) error {
		w := world()
		at, err := w.at(hhmm)
		if err != nil {
			return err
		}
		// The process ends: the loops stop, both databases close, and what
		// lived in memory (the dialog, the centre) is gone.
		if err := w.quit(); err != nil {
			return err
		}
		if err := t.db.Close(); err != nil {
			return err
		}
		if err := t.open(w); err != nil {
			return err
		}
		w.moveTo(at)
		return w.start()
	})
	step(sc, `^the user is not told that the schedule "([^"]+)" failed$`, func(text string) error {
		w := world()
		id, err := w.id(text)
		if err != nil {
			return err
		}
		// No wait: Start fails the jobs left running before it launches the
		// loops, and the restart step returned once both loops were back
		// asleep. The turn of the run before still waits on its dropped
		// dialog: its watcher holds no outcome.
		if failed := w.notifiedFor(ports.NotifyScheduleFailed, id); len(failed) != 0 {
			return fmt.Errorf("the schedule %q was reported failed: %+v", text, failed)
		}
		return nil
	})
	step(sc, `^no confirmation is pending$`, func() error {
		if pending := noErr(t.approvals.Pending()); len(pending) != 0 {
			return fmt.Errorf("pending validations: %+v", pending)
		}
		for _, e := range noErr(t.center.List()) {
			if e.Code == ports.NotifyValidationPending {
				return fmt.Errorf("the centre still lists %+v", e)
			}
		}
		return nil
	})
	step(sc, `^the tool "([^"]+)" never ran and the model received no new request$`, func(name string) error {
		h, err := t.tool(name)
		if err != nil {
			return err
		}
		// The restart step returned once the worker's first claim was over;
		// with no job left to claim and no turn running, nothing can call
		// the model or the tool afterwards.
		w := world()
		open, err := w.openJobs()
		if err != nil {
			return err
		}
		if open != 0 {
			return fmt.Errorf("%d jobs queued or running, want none", open)
		}
		for _, id := range t.convs {
			if t.manager.Running(id) {
				return fmt.Errorf("a turn is running in %s after the restart", id)
			}
		}
		if calls := h.Calls(); len(calls) != 0 {
			return fmt.Errorf("the tool %s ran %d times", name, len(calls))
		}
		if n := len(t.llm.Requests()); n != t.asked {
			return fmt.Errorf("the model received %d requests, %d before the quit", n, t.asked)
		}
		return nil
	})

	step(sc, `^the scheduled turn "([^"]+)" is running in the conversation "([^"]+)"$`, func(text, conv string) error {
		w := world()
		id, err := w.id(text)
		if err != nil {
			return err
		}
		var states []string
		if scheduleSoon(func() bool {
			states, err = w.jobStates(id)
			return err == nil && slices.Equal(states, []string{"succeeded"}) && t.manager.Running(ports.ConversationID(conv))
		}) != nil {
			return fmt.Errorf("jobs of %q: %v (%w), running %v; want a succeeded job and a running turn",
				text, states, err, t.manager.Running(ports.ConversationID(conv)))
		}
		return nil
	})
	step(sc, `^the user stops the turn in the conversation "([^"]+)"$`, func(conv string) error {
		id := ports.ConversationID(conv)
		if !t.manager.Cancel(id) {
			return fmt.Errorf("no turn was running in %s", conv)
		}
		if scheduleSoon(func() bool { return !t.manager.Running(id) }) != nil {
			return errors.New("the turn did not stop")
		}
		return nil
	})
	step(sc, `^the user is told neither that "([^"]+)" finished nor that it failed$`, func(text string) error {
		w := world()
		id, err := w.id(text)
		if err != nil {
			return err
		}
		// The worker's watcher has received the stopped turn's outcome.
		select {
		case <-t.handed:
		case <-time.After(2 * time.Second):
			return errors.New("the stopped turn's outcome never reached the worker")
		}
		for _, code := range []string{scheduleFinished, ports.NotifyScheduleFailed} {
			if got := w.notifiedFor(code, id); len(got) != 0 {
				return fmt.Errorf("%s sent for %q: %+v", code, text, got)
			}
		}
		return nil
	})

	step(sc, `^the conversation "([^"]+)" scheduled the agent task "([^"]+)" with the cron "([^"]+)"$`,
		func(conv, text, expr string) error {
			return world().create(schedule.Draft{
				Kind: ports.ScheduleAgentTurn, Conversation: ports.ConversationID(conv), Text: text, Cron: expr,
			})
		})
	step(sc, `^the user is told nothing about "([^"]+)"$`, func(text string) error {
		w := world()
		id, err := w.id(text)
		if err != nil {
			return err
		}
		// No wait: the cancel fails the job without notifying, and the
		// clock step returned once the worker's claim pass was over.
		for _, code := range []string{scheduleFinished, ports.NotifyScheduleFailed} {
			if got := w.notifiedFor(code, id); len(got) != 0 {
				return fmt.Errorf("%s sent for %q: %+v", code, text, got)
			}
		}
		return nil
	})

	step(sc, `^the user deletes the scheduled conversation "([^"]+)"$`, func(conv string) error {
		return t.keeper.DeleteConversation(context.Background(), ports.ConversationID(conv))
	})
	step(sc, `^the model was never called$`, func() error {
		if n := len(t.llm.Requests()); n != 0 {
			return fmt.Errorf("the model received %d requests", n)
		}
		return nil
	})
}
