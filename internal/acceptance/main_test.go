package acceptance_test

import (
	"os"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest"
)

// TestMain lets the test binary play the supervisor of the embedded
// llama-server, as Kleia's executable does, and the Kleia that crashes in
// the orphan scenario (E16-3).
func TestMain(m *testing.M) {
	llamaserver.RunSupervisorIfAsked()
	llamaservertest.RunParentIfAsked()
	os.Exit(m.Run())
}
