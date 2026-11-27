package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// featurePath is a feature's absolute path, written with slashes
// ("/home/me/Projects"), as an absolute path of the platform: on the drive
// C: on Windows, where /home/me is not absolute. Other paths are unchanged.
func featurePath(p string) string {
	if runtime.GOOS == "windows" && strings.HasPrefix(p, "/") {
		return "C:" + filepath.FromSlash(p)
	}
	return p
}

// Permission request steps (E27-4, ADR 0079): the core tool
// permissions.request in the core world, its conversations those of the
// conversation permission steps, its grants saved through their history.
func initPermissionRequests(sc *godog.ScenarioContext, with convPermsStep) {
	step(sc, `^the core tool permissions\.request$`, func() error {
		if world.core != nil {
			return errors.New("the core is already built")
		}
		world.requests = true
		// Its built-in default (corePolicy): the dialog is its content.
		world.defaults = append(world.defaults, ports.PermissionRule{Pattern: command.PermissionRequestName, Level: ports.LevelAuto})
		return nil
	})
	step(sc, `^the user adds the rule "([^"]+)" at level "([^"]+)" to their rules$`, func(pattern, word string) error {
		level, err := lookup(levels, "level", word)
		if err != nil {
			return err
		}
		if err := world.build(); err != nil {
			return err
		}
		world.rules = append(world.rules, ports.PermissionRule{Pattern: pattern, Level: level})
		// As Settings › Permissions applies a save (corePolicy, SetPolicy).
		p, err := world.policy()
		if err != nil {
			return err
		}
		world.core.SetPolicy(p)
		return nil
	})
	step(sc, `^the tool "([^"]+)" tells the folder of its path$`, func(name string) error {
		if _, err := world.handler(name); err != nil {
			return err
		}
		if world.targeted == nil {
			world.targeted = map[string]bool{}
		}
		world.targeted[name] = true
		return nil
	})
	step(sc, `^the model of "([^"]+)" writes the file "([^"]+)" with the tool "([^"]+)"$`, func(ctx context.Context, name, path, tool string) error {
		return with(func(w *convPermsWorld) error {
			id, err := w.id(name)
			if err != nil {
				return err
			}
			raw, err := json.Marshal(map[string]string{"path": featurePath(path)})
			if err != nil {
				return err
			}
			world.conv = id
			return world.execute(ctx, tool, string(raw))
		})
	})
	step(sc, `^the model of "([^"]+)" asks for the level "([^"]+)" on "([^"]+)" for the recipients "([^"]+)" because "([^"]+)"$`,
		func(ctx context.Context, name, level, tool, recipient, reason string) error {
			return with(func(w *convPermsWorld) error {
				id, err := w.id(name)
				if err != nil {
					return err
				}
				raw, err := json.Marshal(map[string]any{"tool": tool, "level": level, "reason": reason,
					"constraints": map[string]any{"recipients": []string{recipient}}})
				if err != nil {
					return err
				}
				world.conv = id
				return world.execute(ctx, command.PermissionRequestName, string(raw))
			})
		})
	step(sc, `^the user approves for this conversation$`, func() {
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation}, nil
		}
	})
	step(sc, `^the conversations' settings cannot be saved$`, func() error {
		return with(func(w *convPermsWorld) error { w.grants.err = errors.New("disk full"); return nil })
	})
	step(sc, `^the model of "([^"]+)" asks for the level "([^"]+)" on "([^"]+)"(?: inside the folder "([^"]+)")? because "([^"]+)"$`,
		func(ctx context.Context, name, level, tool, folder, reason string) error {
			return with(func(w *convPermsWorld) error {
				id, err := w.id(name)
				if err != nil {
					return err
				}
				args := map[string]any{"tool": tool, "level": level, "reason": reason}
				if folder != "" {
					args["constraints"] = map[string]any{"folders": []string{featurePath(folder)}}
				}
				raw, err := json.Marshal(args)
				if err != nil {
					return err
				}
				world.conv = id
				return world.execute(ctx, command.PermissionRequestName, string(raw))
			})
		})

	step(sc, `^the permission request is answered "([^"]+)"(?: for the scope "([^"]+)")?(?: with the note "([^"]*)")?$`,
		func(status, scope, note string) error {
			got, err := requestAnswer()
			if err != nil {
				return err
			}
			if string(got.Status) != status || (scope != "" && string(got.Scope) != scope) || (note != "" && got.Note != note) {
				return fmt.Errorf("answer %+v, expected the status %q, the scope %q and the note %q", got, status, scope, note)
			}
			return nil
		})
	step(sc, `^the permission dialog shows "([^"]+)" at the level "([^"]+)" with the reason "([^"]+)"$`, func(tool, level, reason string) error {
		ask, err := permissionAsk()
		if err != nil {
			return err
		}
		if ask.Tool != tool || string(ask.Level) != level || ask.Reason != reason {
			return fmt.Errorf("permission asked %+v", ask)
		}
		return nil
	})
	step(sc, `^the permission dialog shows the folder "([^"]+)"$`, func(folder string) error {
		ask, err := permissionAsk()
		if err != nil {
			return err
		}
		if ask.Constraints == nil || !slices.Equal(ask.Constraints.Folders, []string{featurePath(folder)}) {
			return fmt.Errorf("constraints asked %+v", ask.Constraints)
		}
		return nil
	})
	step(sc, `^the permission dialog says the request is above the user's rules$`, func() error {
		ask, err := permissionAsk()
		if err != nil {
			return err
		}
		if !ask.AboveCeiling {
			return errors.New("the request is not marked above the user's rules")
		}
		return nil
	})
	step(sc, `^the rules of "([^"]+)" give "([^"]+)" the level "([^"]+)"(?: inside the folder "([^"]+)")?$`, func(name, tool, word, folder string) error {
		level, err := lookup(levels, "level", word)
		if err != nil {
			return err
		}
		return with(func(w *convPermsWorld) error {
			id, err := w.id(name)
			if err != nil {
				return err
			}
			set, found, err := w.hist.Settings().ConversationSettings(context.Background(), id)
			if err != nil || !found {
				return fmt.Errorf("settings found %v, %w", found, err)
			}
			i := slices.IndexFunc(set.Permissions, func(r ports.PermissionRule) bool { return r.Pattern == tool })
			if i < 0 {
				return fmt.Errorf("no rule %q in %+v", tool, set.Permissions)
			}
			r := set.Permissions[i]
			if r.Level != level {
				return fmt.Errorf("rule %q at level %q, expected %q", tool, r.Level, level)
			}
			if folder == "" && r.Constraints != nil {
				return fmt.Errorf("rule %q has constraints %+v", tool, r.Constraints)
			}
			if folder != "" && (r.Constraints == nil || !slices.Equal(r.Constraints.Folders, []string{featurePath(folder)})) {
				return fmt.Errorf("rule %q has constraints %+v, expected the folder %q", tool, r.Constraints, folder)
			}
			return nil
		})
	})
}

// requestAnswer is the structured result of the last permission request.
func requestAnswer() (command.RequestAnswer, error) {
	var a command.RequestAnswer
	if world.result.Status != command.StatusSuccess {
		return a, fmt.Errorf("the request ended with %q: %s", world.result.Status, world.result.Note)
	}
	if err := json.Unmarshal(world.result.Output.Data, &a); err != nil {
		return a, fmt.Errorf("structured result %s: %w", world.result.Output.Data, err)
	}
	return a, nil
}

// permissionAsk is the permission the last validation asks for.
func permissionAsk() (ports.PermissionAsk, error) {
	req, err := lastApproval()
	if err != nil {
		return ports.PermissionAsk{}, err
	}
	if req.View != ports.ViewPermission || req.Permission == nil {
		return ports.PermissionAsk{}, fmt.Errorf("validation of %s with the view %q: no permission", req.Tool, req.View)
	}
	return *req.Permission, nil
}
