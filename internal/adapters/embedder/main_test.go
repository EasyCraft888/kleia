package embedder_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest"
	"github.com/easycraft/kleia/internal/adapters/procsup"
)

func TestMain(m *testing.M) {
	procsup.RunSupervisorIfAsked()
	if _, err := llamaservertest.Build(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
