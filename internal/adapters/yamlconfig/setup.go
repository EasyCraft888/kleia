package yamlconfig

import (
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// setupFile is the setup wizard of the first launch (E38-15); absent: the
// user never finished it.
type setupFile struct {
	// CompletedAt is when the user last finished the wizard, RFC 3339.
	CompletedAt string `yaml:"completed_at,omitempty"`
}

// settings validates the section: the date, when set, is RFC 3339.
func (setup *setupFile) settings(add func(format string, arguments ...any)) ports.SetupSettings {
	if setup == nil || setup.CompletedAt == "" {
		return ports.SetupSettings{}
	}
	completedAt, err := time.Parse(time.RFC3339, setup.CompletedAt)
	if err != nil {
		add("setup.completed_at: an RFC 3339 date is required")
		return ports.SetupSettings{}
	}
	return ports.SetupSettings{CompletedAt: completedAt}
}

func setupToFile(settings ports.SetupSettings) *setupFile {
	if !settings.Completed() {
		return nil
	}
	return &setupFile{CompletedAt: settings.CompletedAt.UTC().Format(time.RFC3339)}
}
