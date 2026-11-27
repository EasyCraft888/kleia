package main

import (
	"context"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

func TestDefaultGrantsWaitForTheSettings(t *testing.T) {
	d := &defaultGrants{}
	ctx := context.Background()
	if err := d.save(ctx, ports.Grant{Tool: "files.write"}); err == nil {
		t.Fatal("saved before the settings exist")
	}
	var saved []ports.Grant
	d.saveWith(func(g ports.Grant) error { saved = append(saved, g); return nil })
	if err := d.save(ctx, ports.Grant{Tool: "email.send"}); err != nil || len(saved) != 1 {
		t.Fatalf("%v %+v", err, saved)
	}
}

func TestGrantableTools(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "files.*", "auto", "files.delete", "forbidden")
	reg := registry.New()
	for _, h := range []*commandtest.Handler{commandtest.NewHandler("files.write"), commandtest.NewHandler("files.delete"), commandtest.NewHandler("mail.send")} {
		if h.Name == "mail.send" {
			h.OnceOnly = true
		}
		cmd, err := env.Core.Wrap(h)
		if err != nil {
			t.Fatal(err)
		}
		if err := reg.Register(cmd); err != nil {
			t.Fatal(err)
		}
	}
	ok := grantable(reg, env.Core.Policy)
	if got := grantableTools(reg, ok)(); len(got) != 1 || got[0] != "files.write" || ok("nothing.here") {
		t.Fatalf("%v", got)
	}
}

func TestCorePolicyHoldsTheDefaultsGrants(t *testing.T) {
	p, err := corePolicy(nil, ports.ContaminationSettings{}, []ports.Grant{{Tool: "email.send"}})
	if err != nil {
		t.Fatal(err)
	}
	if scope, ok := p.Dedicated("email.send", nil, nil); !ok || scope != ports.ScopeDefaults {
		t.Errorf("%q %v", scope, ok)
	}
}
