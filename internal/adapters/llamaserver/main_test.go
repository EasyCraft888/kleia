package llamaserver_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest"
)

// TestMain lets the test binary play the supervisor (as Kleia's executable
// does) and the parent of the orphan test.
func TestMain(m *testing.M) {
	llamaserver.RunSupervisorIfAsked()
	llamaservertest.RunParentIfAsked()
	if _, err := llamaservertest.Build(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
