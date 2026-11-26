package acceptance_test

import (
	"os"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/procsup"
)

// TestMain lets the test binary play the supervisor of the programs Kleia
// runs (whisper-cli), as Kleia's executable does.
func TestMain(m *testing.M) {
	procsup.RunSupervisorIfAsked()
	os.Exit(m.Run())
}
