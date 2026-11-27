package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// Constraint steps (E27-2, ADR 0079): the real files and email tools behind
// the real core, the user's rules with constraints as the composition root
// builds the policy (corePolicy: the modules' defaults under them), a
// conversation's own rules read by the core on each call. "~" is the
// scenario's temporary home folder; emails leave through a recording
// sender, never a server.
type constraintsWorld struct {
	home     string // resolved: no symbolic link
	allowed  []string
	user     []ports.PermissionRule
	conv     []ports.PermissionRule // nil: the conversation has no rules of its own
	accounts []string
	sender   *recordingSender
	approver *commandtest.Approver
	session  bool // the user approves every call for the session
	// grants are the dedicated grants of the user's defaults (ADR 0079);
	// tainted, the conversation holds external content; always, the user
	// answers "yes, always, even in contaminated conversations" for it.
	grants  []ports.Grant
	tainted bool
	always  bool
	perms   *commandtest.Permissions

	core     *command.Core
	registry *registry.Registry
	result   command.Result
	asked    int // approvals requested by the last call
	saved    error
}

const constraintsConversation ports.ConversationID = "constrained"

// recordingSender records the emails email.send sends.
type recordingSender struct {
	mu   sync.Mutex
	sent []email.Draft
}

func (s *recordingSender) Send(_ context.Context, d email.Draft) (email.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, d)
	return email.Receipt{MessageIDHeader: fmt.Sprintf("<%d@kleia.test>", len(s.sent))}, nil
}

func newConstraintsWorld() (*constraintsWorld, error) {
	tmp, err := os.MkdirTemp("", "kleia-constraints-")
	if err != nil {
		return nil, err
	}
	home, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return nil, err
	}
	w := &constraintsWorld{home: home, sender: &recordingSender{}}
	w.approver = &commandtest.Approver{Log: &commandtest.Log{}}
	w.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		if w.always {
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation, EvenContaminated: true}, nil
		}
		scope := ports.ScopeOnce
		if w.session {
			scope = ports.ScopeSession
		}
		return ports.Decision{Verdict: ports.VerdictApproved, Scope: scope}, nil
	}
	return w, nil
}

// path expands "~" to the scenario's home folder.
func (w *constraintsWorld) path(p string) string {
	if p == "~" {
		return w.home
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(w.home, filepath.FromSlash(rest))
	}
	return p
}

// entries splits "a, b" into its entries.
func entries(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

func (w *constraintsWorld) settings() ports.Settings {
	s := ports.Settings{AllowedFolders: w.allowed}
	if len(w.accounts) > 0 {
		accounts := map[string]ports.AccountConfig{}
		for _, id := range w.accounts {
			cfg, _ := json.Marshal(map[string]any{
				"username": id, "address": id + "@kleia.test",
				"imap": map[string]any{"host": "imap." + id + ".test"},
				"smtp": map[string]any{"host": "smtp." + id + ".test", "savesSentCopy": true},
			})
			accounts[id] = ports.AccountConfig{Kind: email.KindIMAPSMTP, Config: cfg}
		}
		s.Modules = map[string]ports.ModuleConfig{email.ID: {Enabled: true, Accounts: accounts}}
	}
	return s
}

// ceiling is the user's policy as corePolicy builds it: their rules over
// the modules' defaults.
func (w *constraintsWorld) ceiling() (*policy.Policy, error) {
	defaults := append(files.Defaults(), email.DefaultRules...)
	p, err := policy.WithDefaults(w.user, defaults...)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	return p.WithGrants(w.grants), nil
}

func (w *constraintsWorld) build() error {
	if w.core != nil {
		return nil
	}
	p, err := w.ceiling()
	if err != nil {
		return err
	}
	perms := &commandtest.Permissions{}
	if w.conv != nil {
		perms.Set(constraintsConversation, w.conv...)
	}
	w.perms = perms
	core, err := command.NewCore(command.Deps{Policy: p, Approver: w.approver,
		Journal: &commandtest.Journal{Log: &commandtest.Log{}}, Permissions: perms,
		Grants: &commandtest.Grants{Perms: perms}})
	if err != nil {
		return err
	}
	deps := files.Deps{Settings: w.settings}
	handlers := files.Handlers(deps)
	handlers = append(handlers, email.Tools(email.Deps{
		Settings: w.settings,
		OpenSender: map[string]func(email.Account) (email.Sender, error){
			email.KindIMAPSMTP: func(email.Account) (email.Sender, error) { return w.sender, nil },
		},
	})...)
	reg := registry.New()
	for _, h := range handlers {
		cmd, err := core.Wrap(h)
		if err != nil {
			return err
		}
		if err := reg.Register(cmd); err != nil {
			return err
		}
	}
	w.core, w.registry = core, reg
	return nil
}

func (w *constraintsWorld) call(ctx context.Context, tool string, args map[string]any) error {
	if err := w.build(); err != nil {
		return err
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	before := len(w.approver.Requests())
	inv := command.Invocation{Conversation: constraintsConversation, Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}},
		Contaminated: w.tainted}
	res, err := w.registry.Execute(ctx, inv, ports.ToolCall{ID: "call", Name: tool, Args: raw})
	if err != nil {
		return err
	}
	w.result = res
	w.asked = len(w.approver.Requests()) - before
	return nil
}

func (w *constraintsWorld) rule(tool, level string, c *ports.Constraints) (ports.PermissionRule, error) {
	l, err := lookup(levels, "level", level)
	if err != nil {
		return ports.PermissionRule{}, err
	}
	return ports.PermissionRule{Pattern: tool, Level: l, Constraints: c}, nil
}

func (w *constraintsWorld) folders(paths string) []string {
	var out []string
	for _, p := range entries(paths) {
		out = append(out, w.path(p))
	}
	return out
}

func initConstraints(sc *godog.ScenarioContext) {
	var w *constraintsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		if w != nil {
			_ = os.RemoveAll(w.home)
		}
		return ctx, err
	})
	with := func(fn func(*constraintsWorld) error) error {
		if w == nil {
			var err error
			if w, err = newConstraintsWorld(); err != nil {
				return err
			}
		}
		return fn(w)
	}
	initConstraintsGiven(sc, with)
	initConstraintsWhen(sc, with)
	initConstraintsThen(sc, with)
}

type constraintsStep = func(func(*constraintsWorld) error) error

func initConstraintsGiven(sc *godog.ScenarioContext, with constraintsStep) {
	step(sc, `^the files tools may reach the folder "([^"]+)"$`, func(folder string) error {
		return with(func(w *constraintsWorld) error { w.allowed = append(w.allowed, w.path(folder)); return nil })
	})
	userRule := func(tool, level string, c *ports.Constraints) error {
		return with(func(w *constraintsWorld) error {
			r, err := w.rule(tool, level, c)
			w.user = append(w.user, r)
			return err
		})
	}
	convRule := func(tool, level string, c *ports.Constraints) error {
		return with(func(w *constraintsWorld) error {
			r, err := w.rule(tool, level, c)
			w.conv = append(w.conv, r)
			return err
		})
	}
	step(sc, `^the user's rule "([^"]+)" at level "([^"]+)" within the folders "([^"]+)"(, refused outside)?$`, func(tool, level, paths, refused string) error {
		return with(func(w *constraintsWorld) error {
			c := &ports.Constraints{Folders: w.folders(paths), Outside: ports.LevelConfirm}
			if refused != "" {
				c.Outside = ports.LevelForbidden
			}
			return userRule(tool, level, c)
		})
	})
	step(sc, `^the user's rule "([^"]+)" at level "([^"]+)" for the recipients "([^"]+)"$`, func(tool, level, recipients string) error {
		return userRule(tool, level, &ports.Constraints{Recipients: entries(recipients)})
	})
	step(sc, `^the user's rule "([^"]+)" at level "([^"]+)" for the accounts "([^"]+)"$`, func(tool, level, accounts string) error {
		return userRule(tool, level, &ports.Constraints{Accounts: entries(accounts)})
	})
	step(sc, `^the conversation's rule "([^"]+)" at level "([^"]+)" within the folders "([^"]+)"$`, func(tool, level, paths string) error {
		return with(func(w *constraintsWorld) error {
			return convRule(tool, level, &ports.Constraints{Folders: w.folders(paths)})
		})
	})
	step(sc, `^the conversation's rule "([^"]+)" at level "([^"]+)"$`, func(tool, level string) error {
		return convRule(tool, level, nil)
	})
	step(sc, `^the file "([^"]+)" exists already$`, func(path string) error {
		return with(func(w *constraintsWorld) error { return writeFile(w.path(path), "keep") })
	})
	step(sc, `^"([^"]+)" is a link to "([^"]+)"$`, func(link, target string) error {
		return with(func(w *constraintsWorld) error {
			if err := os.Symlink(w.path(target), w.path(link)); err != nil {
				return godog.ErrSkip
			}
			return nil
		})
	})
	step(sc, `^the email account "([^"]+)"$`, func(id string) error {
		return with(func(w *constraintsWorld) error { w.accounts = append(w.accounts, id); return nil })
	})
	step(sc, `^the user trusts "([^"]+)" even when contaminated within the folders "([^"]+)"$`, func(tool, paths string) error {
		return with(func(w *constraintsWorld) error {
			w.grants = append(w.grants, ports.Grant{Tool: tool, Constraints: &ports.Constraints{Folders: w.folders(paths)}})
			return nil
		})
	})
	step(sc, `^the conversation of the files holds external content$`, func() error {
		return with(func(w *constraintsWorld) error { w.tainted = true; return nil })
	})
	step(sc, `^the user answers "yes, always, even in contaminated conversations" for this conversation$`, func() error {
		return with(func(w *constraintsWorld) error { w.always = true; return nil })
	})
	step(sc, `^the user approves every call for the session$`, func() error {
		return with(func(w *constraintsWorld) error { w.session = true; return nil })
	})
}

func initConstraintsWhen(sc *godog.ScenarioContext, with constraintsStep) {
	step(sc, `^the model creates the file "([^"]+)"$`, func(ctx context.Context, path string) error {
		return with(func(w *constraintsWorld) error {
			return w.call(ctx, files.CreateName, map[string]any{"path": w.path(path), "content": "x"})
		})
	})
	step(sc, `^the model deletes the file "([^"]+)"$`, func(ctx context.Context, path string) error {
		return with(func(w *constraintsWorld) error {
			return w.call(ctx, files.DeleteName, map[string]any{"paths": []string{w.path(path)}})
		})
	})
	step(sc, `^the model searches "([^"]+)" for the files named "([^"]+)"$`, func(ctx context.Context, folder, name string) error {
		return with(func(w *constraintsWorld) error {
			return w.call(ctx, files.SearchName, map[string]any{"folder": w.path(folder), "name": name})
		})
	})
	step(sc, `^the model lists the emails of (?:"([^"]+)"|every account)$`, func(ctx context.Context, account string) error {
		return with(func(w *constraintsWorld) error {
			args := map[string]any{}
			if account != "" {
				args["account"] = account
			}
			return w.call(ctx, email.ToolList, args)
		})
	})
	step(sc, `^the model sends an email (?:from "([^"]+)" )?to "([^"]+)"$`, func(ctx context.Context, account, to string) error {
		return with(func(w *constraintsWorld) error {
			args := map[string]any{"to": []string{to}, "subject": "Hello", "body": "Hi."}
			if account != "" {
				args["account"] = account
			}
			return w.call(ctx, email.ToolSend, args)
		})
	})
	step(sc, `^the user saves for the conversation the rule "([^"]+)" at level "([^"]+)" within the folders "([^"]+)"$`, func(tool, level, paths string) error {
		return with(func(w *constraintsWorld) error {
			ctx := context.Background()
			store := memstore.New()
			if err := store.Save(ctx, ports.Conversation{ID: constraintsConversation}); err != nil {
				return err
			}
			svc := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
				Store:   store,
				Ceiling: func() *policy.Policy { p, _ := w.ceiling(); return p },
				Tools:   func() []string { return []string{files.CreateName} },
			})
			w.saved = svc.SetPermissions(ctx, string(constraintsConversation), []wails.PermissionView{{
				Pattern: tool, Level: level, Constraints: &wails.ConstraintsView{Folders: entries(paths)},
			}})
			return nil
		})
	})
}

func initConstraintsThen(sc *godog.ScenarioContext, with constraintsStep) {
	step(sc, `^the call runs without asking$`, func() error {
		return with(func(w *constraintsWorld) error {
			if w.result.Status != command.StatusSuccess || w.result.Decision != ports.DecisionAuto || w.asked != 0 {
				return fmt.Errorf("result %+v, %d requests", w.result, w.asked)
			}
			return nil
		})
	})
	step(sc, `^the user is asked because the call is outside the constraints$`, func() error {
		return with(func(w *constraintsWorld) error {
			reqs := w.approver.Requests()
			if w.asked != 1 || reqs[len(reqs)-1].Reason != ports.ReasonConstraint {
				return fmt.Errorf("%d requests for the last call: %+v", w.asked, reqs)
			}
			// Approved; the tool may still fail on its own (an email account
			// no server answers for).
			if w.result.Decision != ports.DecisionApproved {
				return fmt.Errorf("result %+v", w.result)
			}
			return nil
		})
	})
	step(sc, `^the call is refused as outside the constraints$`, func() error {
		return with(func(w *constraintsWorld) error {
			if w.result.Status != command.StatusForbidden || !strings.Contains(w.result.Note, "outside") {
				return fmt.Errorf("result %+v", w.result)
			}
			return nil
		})
	})
	step(sc, `^the last dialog offered "yes, this time" only$`, func() error {
		return with(func(w *constraintsWorld) error {
			reqs := w.approver.Requests()
			if len(reqs) == 0 || !slices.Equal(reqs[len(reqs)-1].Scopes, []ports.Scope{ports.ScopeOnce}) {
				return fmt.Errorf("requests %+v", reqs)
			}
			return nil
		})
	})
	step(sc, `^the conversation of the files (trusts nothing|trusts "([^"]+)" within the folders "([^"]+)") even when contaminated$`, func(_, tool, paths string) error {
		return with(func(w *constraintsWorld) error {
			grants, err := w.perms.ContaminatedGrants(context.Background(), constraintsConversation)
			if err != nil {
				return err
			}
			if tool == "" {
				if len(grants) != 0 {
					return fmt.Errorf("grants %+v", grants)
				}
				return nil
			}
			if len(grants) != 1 || grants[0].Tool != tool || grants[0].Constraints == nil || !slices.Equal(grants[0].Constraints.Folders, w.folders(paths)) {
				return fmt.Errorf("grants %+v", grants)
			}
			return nil
		})
	})
	step(sc, `^the user is not asked$`, func() error {
		return with(func(w *constraintsWorld) error {
			if w.asked != 0 {
				return fmt.Errorf("%d requests", w.asked)
			}
			return nil
		})
	})
	step(sc, `^the user was asked (\d+) times?$`, func(n int) error {
		return with(func(w *constraintsWorld) error {
			if got := len(w.approver.Requests()); got != n {
				return fmt.Errorf("%d requests, want %d", got, n)
			}
			return nil
		})
	})
	step(sc, `^the file "([^"]+)" exists$`, func(path string) error {
		return with(func(w *constraintsWorld) error {
			_, err := os.Stat(w.path(path))
			return err
		})
	})
	step(sc, `^(\d+) emails? (?:has|have) been sent$`, func(n int) error {
		return with(func(w *constraintsWorld) error {
			w.sender.mu.Lock()
			defer w.sender.mu.Unlock()
			if len(w.sender.sent) != n {
				return fmt.Errorf("%d emails sent, want %d", len(w.sender.sent), n)
			}
			return nil
		})
	})
	step(sc, `^the search finds "([^"]+)" only$`, func(name string) error {
		return with(func(w *constraintsWorld) error {
			var found []files.Match
			if err := json.Unmarshal(w.result.Output.Data, &found); err != nil {
				return fmt.Errorf("result %s: %w", w.result.Status, err)
			}
			if len(found) != 1 || found[0].Name != name {
				return fmt.Errorf("matches %+v", found)
			}
			return nil
		})
	})
	step(sc, `^the model is still offered the tool "([^"]+)"$`, func(tool string) error {
		return with(func(w *constraintsWorld) error {
			if err := w.build(); err != nil {
				return err
			}
			var names []string
			for _, t := range w.registry.Tools(context.Background(), constraintsConversation) {
				names = append(names, t.Name)
			}
			if !slices.Contains(names, tool) {
				return fmt.Errorf("offered %v", names)
			}
			return nil
		})
	})
	step(sc, `^the save is refused with the code "([^"]+)" for the pattern "([^"]+)" and the kind "([^"]+)"$`, func(code, pattern, kind string) error {
		return with(func(w *constraintsWorld) error {
			coded, ok := errcode.As(w.saved)
			if !ok || string(coded.Code) != code || coded.Params["pattern"] != pattern || coded.Params["kind"] != kind {
				return fmt.Errorf("save: %w", errors.Join(w.saved, errors.New("not the expected code")))
			}
			return nil
		})
	})
}
