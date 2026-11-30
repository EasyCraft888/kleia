package yamlconfig_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
)

func TestExplainCommandsDefaultsOn(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("version: 1\n"))
	if len(problems) > 0 || !settings.ExplainsCommands() {
		t.Fatalf("explain commands %v, problems %v", settings.ExplainsCommands(), problems)
	}
}

func TestExplainCommandsRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	offset := false
	settings.ExplainCommands = &offset
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) > 0 || got.ExplainsCommands() {
		t.Fatalf("explain commands %v, problems %v", got.ExplainsCommands(), problems)
	}
	clone := got.Clone()
	*clone.ExplainCommands = true
	if got.ExplainsCommands() {
		t.Fatal("the clone shares the switch")
	}
}
