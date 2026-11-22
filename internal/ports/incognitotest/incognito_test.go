package incognitotest_test

import (
	"context"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/incognitotest"
)

func TestFakeSwitches(t *testing.T) {
	f := incognitotest.New()
	ch, cancel := f.Subscribe()
	defer cancel()
	if f.State().Active {
		t.Fatal("starts off")
	}
	ctx := context.Background()
	_ = f.Activate(ctx)
	if st := <-ch; !st.Active || !st.Switches.Logs {
		t.Fatalf("activate: %+v", st)
	}
	f.Set(true, ports.IncognitoSettings{History: true})
	if st := f.State(); !st.Active || st.Switches.Logs || !st.Switches.History {
		t.Fatalf("set: %+v", st)
	}
	<-ch
	_ = f.Deactivate(ctx)
	if st := <-ch; st.Active {
		t.Fatalf("deactivate: %+v", st)
	}
}
