package whispercpp_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/procsup"
	"github.com/easycraft/kleia/internal/adapters/whispercpp/whispercpptest"
)

// TestMain lets the test binary play the supervisor, as Kleia's executable
// does, and builds the fake programs once.
func TestMain(m *testing.M) {
	procsup.RunSupervisorIfAsked()
	if _, err := whispercpptest.Build(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
