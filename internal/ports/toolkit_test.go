package ports_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestToolkitDefaultsToTheLocalStack(t *testing.T) {
	var tk ports.ToolkitSettings
	if got := tk.BaseURL(); got != ports.DefaultToolkitURL {
		t.Errorf("BaseURL = %q", got)
	}
	if tk.LeavesMachine() {
		t.Error("the local stack leaves the machine")
	}
	if got := tk.HealthURL(); got != "http://127.0.0.1:8765/health" {
		t.Errorf("HealthURL = %q", got)
	}
}

func TestToolkitProvider(t *testing.T) {
	tk := ports.ToolkitSettings{URL: " https://toolkit.example.com/ ", Trusted: true}
	p := tk.Provider()
	want := ports.ProviderConfig{ID: ports.KleiaToolkit, Kind: "openai", BaseURL: "https://toolkit.example.com/v1", Local: true, Trusted: true}
	if p.ID != want.ID || p.Kind != want.Kind || p.BaseURL != want.BaseURL || p.Local != want.Local || p.Trusted != want.Trusted || p.APIKey != "" {
		t.Errorf("Provider = %+v", p)
	}
}

func TestToolkitLeavesMachine(t *testing.T) {
	for url, want := range map[string]bool{
		"http://localhost:9000":     false,
		"http://[::1]:8765":         false,
		"https://toolkit.example":   true,
		"http://192.168.1.10:8765/": true,
	} {
		if got := (ports.ToolkitSettings{URL: url}).LeavesMachine(); got != want {
			t.Errorf("%s: LeavesMachine = %v", url, got)
		}
	}
	if (ports.ToolkitSettings{URL: "https://toolkit.example", Trusted: true}).LeavesMachine() {
		t.Error("a trusted toolkit leaves the machine")
	}
}
