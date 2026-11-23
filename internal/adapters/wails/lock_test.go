package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/locktest"
)

func lockedFake() *locktest.Lock {
	l := locktest.New()
	l.Set(ports.LockState{Decision: ports.LockLocked})
	return l
}

func TestLockServiceDelegatesToTheLock(t *testing.T) {
	ctx := context.Background()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if err := wails.NewPreferencesService(store).SetLanguage("fr"); err != nil {
		t.Fatal(err)
	}
	l := locktest.New()
	svc := wails.NewLockService(l, store)
	if got := svc.Language(); got != "fr" {
		t.Errorf("language %q", got)
	}
	if err := svc.SetPassphrase(ctx, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if got := svc.State(); got != (wails.LockStateView{Decision: "locked", Factor: "none", Platform: "none"}) {
		t.Errorf("state %+v", got)
	}
	creds := wails.LockCredentialsView{Passphrase: "correct horse battery", Factor: wails.FactorAnswerView{Kind: "totp", Code: "123456"}}
	if err := svc.Unlock(ctx, creds); err != nil {
		t.Fatal(err)
	}
	if err := svc.ChangePassphrase(ctx, creds, "another passphrase"); err != nil {
		t.Fatal(err)
	}
	if err := svc.LockNow(ctx); err != nil {
		t.Fatal(err)
	}
	err := svc.Disable(ctx, creds)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.LockLocked {
		t.Errorf("disable while locked: %v", err)
	}
	err = svc.Decline(ctx)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.LockLocked {
		t.Errorf("decline while locked: %v", err)
	}
	calls := l.Calls()
	if unlock := calls[2]; unlock.Method != locktest.MethodUnlock || unlock.Credentials.Factor.Kind != ports.FactorTOTP ||
		unlock.Credentials.Passphrase != locktest.Redacted || unlock.Credentials.Factor.Code != locktest.Redacted {
		t.Errorf("unlock call %+v", unlock)
	}
	l.Fail(locktest.MethodUnlock, errors.New("go error text"))
	err = svc.Unlock(ctx, creds)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.Internal {
		t.Errorf("an uncoded failure: %v", err)
	}
}

func TestLockServiceEnrollsTOTP(t *testing.T) {
	ctx := context.Background()
	l := locktest.New()
	l.Set(ports.LockState{Decision: ports.LockUnlocked})
	l.SetEnrollment(ports.TOTPEnrollment{Secret: "SECRET", URI: "otpauth://totp/Kleia?secret=SECRET"})
	l.SetRecoveryCodes([]string{"AAAAA-AAAAA"})
	svc := wails.NewLockService(l, yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml")))
	creds := wails.LockCredentialsView{Passphrase: "correct horse battery"}
	e, err := svc.BeginTOTP(ctx, creds)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(e); string(raw) != `{"secret":"SECRET","uri":"otpauth://totp/Kleia?secret=SECRET"}` {
		t.Errorf("enrollment %s", raw)
	}
	codes, err := svc.ConfirmTOTP(ctx, "123456")
	if err != nil || len(codes) != 1 || codes[0] != "AAAAA-AAAAA" {
		t.Fatalf("confirm: %v %v", codes, err)
	}
	if got := svc.State().Factor; got != "totp" {
		t.Errorf("factor %s", got)
	}
	if err := svc.ClearFactor(ctx, creds); err != nil {
		t.Fatal(err)
	}
	_, err = svc.ConfirmTOTP(ctx, "123456")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.LockNotEnrolled {
		t.Errorf("confirm with nothing pending: %v", err)
	}
	l.Fail(locktest.MethodBeginTOTP, errors.New("go error text"))
	if _, err := svc.BeginTOTP(ctx, creds); err == nil {
		t.Error("begin: no error")
	}
	if err := svc.ClearFactor(ctx, creds); err == nil {
		t.Error("clear with no factor: no error")
	}
}

func TestLockServiceEnrollsThePlatform(t *testing.T) {
	ctx := context.Background()
	l := locktest.New()
	l.Set(ports.LockState{Decision: ports.LockUnlocked, Platform: ports.PlatformTouchID})
	l.SetRecoveryCodes([]string{"AAAAA-AAAAA"})
	svc := wails.NewLockService(l, yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml")))
	creds := wails.LockCredentialsView{Passphrase: "correct horse battery"}
	if err := svc.BeginPlatform(ctx, creds); err != nil {
		t.Fatal(err)
	}
	codes, err := svc.ConfirmPlatform(ctx, "Use Touch ID to enroll it in Kleia")
	if err != nil || len(codes) != 1 {
		t.Fatalf("confirm: %v %v", codes, err)
	}
	if got := svc.State(); got.Factor != "platform" || got.Platform != "touch_id" {
		t.Errorf("state %+v", got)
	}
	calls := l.Calls()
	if confirm := calls[1]; confirm.Method != locktest.MethodConfirmPlatform || confirm.Reason != "Use Touch ID to enroll it in Kleia" {
		t.Errorf("confirm call %+v", confirm)
	}
	l.Set(ports.LockState{Decision: ports.LockUnlocked})
	err = svc.BeginPlatform(ctx, creds)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.LockFactorUnavailable {
		t.Errorf("begin without a platform authenticator: %v", err)
	}
	if _, err := svc.ConfirmPlatform(ctx, "x"); err == nil {
		t.Error("confirm without a platform authenticator: no error")
	}
}

func TestLockGate(t *testing.T) {
	if err := wails.LockGate(nil)(); err != nil {
		t.Errorf("no lock: %v", err)
	}
	l := lockedFake()
	gate := wails.LockGate(l)
	if coded, ok := errcode.As(gate()); !ok || coded.Code != errcode.LockLocked {
		t.Errorf("locked: %v", gate())
	}
	for _, d := range []ports.LockDecision{ports.LockUndecided, ports.LockOpen, ports.LockUnlocked} {
		l.Set(ports.LockState{Decision: d})
		if err := gate(); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}
}

func TestTheAttachmentRouteIsNotFoundWhileLocked(t *testing.T) {
	assets := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("frontend")) })
	served := 0
	attachments := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { served++ })
	l := lockedFake()
	h := wails.AssetMiddleware(attachments, wails.LockGate(l))(assets)
	if rec := serve(h, http.MethodGet, wails.AttachmentRoute+"abc"); rec.Code != http.StatusNotFound || served != 0 {
		t.Errorf("locked: %d, served %d", rec.Code, served)
	}
	if rec := serve(h, http.MethodGet, "/index.html"); rec.Body.String() != "frontend" {
		t.Errorf("the unlock screen's assets: %q", rec.Body.String())
	}
	l.Set(ports.LockState{Decision: ports.LockUnlocked})
	if serve(h, http.MethodGet, wails.AttachmentRoute+"abc"); served != 1 {
		t.Errorf("unlocked: served %d", served)
	}
}
