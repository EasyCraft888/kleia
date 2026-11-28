package ports_test

import (
	"slices"
	"testing"
	"time"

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

func TestResolveProvider(t *testing.T) {
	s := ports.Settings{
		Providers: []ports.ProviderConfig{{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1"}},
		Toolkit:   ports.ToolkitSettings{URL: "http://localhost:9000"},
	}
	if p, ok := ports.ResolveProvider(s, ports.KleiaToolkit); !ok || p.BaseURL != "http://localhost:9000/v1" {
		t.Errorf("toolkit: %+v %v", p, ok)
	}
	if p, ok := ports.ResolveProvider(s, "openai"); !ok || p.ID != "openai" {
		t.Errorf("openai: %+v %v", p, ok)
	}
	if _, ok := ports.ResolveProvider(s, "gone"); ok {
		t.Error("an unknown provider resolved")
	}
}

func TestToolkitUsers(t *testing.T) {
	var s ports.Settings
	if users := ports.ToolkitUsers(s); len(users) != 0 {
		t.Errorf("no choice: %v", users)
	}
	s.Transcription.Provider = ports.KleiaToolkit
	s.Knowledge.Embedder.Provider = ports.KleiaToolkit
	s.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {"embedded", ports.KleiaToolkit}, ports.DocumentImage: {ports.KleiaToolkit}}
	want := []ports.Capability{ports.CapabilityTranscription, ports.CapabilityDocumentAnalysis, ports.CapabilityEmbedding}
	if users := ports.ToolkitUsers(s); !slices.Equal(users, want) {
		t.Errorf("users = %v, want %v", users, want)
	}
}

// TestToolkitKeyFits: the toolkit's key fits the host it was saved for
// only; with no binding it fits nothing.
func TestToolkitKeyFits(t *testing.T) {
	for _, c := range []struct {
		tk   ports.ToolkitSettings
		fits bool
	}{
		{ports.ToolkitSettings{}, false},
		{ports.ToolkitSettings{APIKey: "provider/kleia_toolkit"}, false},
		{ports.ToolkitSettings{APIKey: "provider/kleia_toolkit", APIKeyFor: ports.DefaultToolkitURL}, true},
		{ports.ToolkitSettings{URL: "https://T.example/", APIKey: "provider/kleia_toolkit", APIKeyFor: "https://t.example"}, true},
		{ports.ToolkitSettings{URL: "https://t.example", APIKey: "provider/kleia_toolkit", APIKeyFor: "https://other.example"}, false},
		{ports.ToolkitSettings{URL: "https://t.example", APIKeyFor: "https://t.example"}, false},
	} {
		if got := c.tk.KeyFits(); got != c.fits {
			t.Errorf("%+v: KeyFits = %t, want %t", c.tk, got, c.fits)
		}
	}
}

// TestToolkitKeyTransport: a key travels over https, or over http to
// loopback only, trusted or not.
func TestToolkitKeyTransport(t *testing.T) {
	for _, c := range []struct {
		tk      ports.ToolkitSettings
		allowed bool
	}{
		{ports.ToolkitSettings{}, true},
		{ports.ToolkitSettings{URL: "http://localhost:9000"}, true},
		{ports.ToolkitSettings{URL: "http://[::1]:8765"}, true},
		{ports.ToolkitSettings{URL: "https://toolkit.example.com"}, true},
		{ports.ToolkitSettings{URL: "HTTPS://toolkit.example.com"}, true},
		{ports.ToolkitSettings{URL: "http://192.168.1.10:8765"}, false},
		{ports.ToolkitSettings{URL: "http://192.168.1.10:8765", Trusted: true}, false},
		{ports.ToolkitSettings{URL: "http://%zz"}, false},
	} {
		if got := c.tk.KeyTransportAllowed(); got != c.allowed {
			t.Errorf("%+v: KeyTransportAllowed = %t, want %t", c.tk, got, c.allowed)
		}
	}
}

func TestToolkitUsersEndWithTheVectorStore(t *testing.T) {
	var s ports.Settings
	s.Knowledge.Embedder.Provider = ports.KleiaToolkit
	s.Knowledge.Store.Provider = ports.KleiaToolkit
	want := []ports.Capability{ports.CapabilityEmbedding, ports.CapabilityVectorStore}
	if users := ports.ToolkitUsers(s); !slices.Equal(users, want) {
		t.Errorf("users = %v, want %v", users, want)
	}
}

func TestToolkitStoreConsentMissing(t *testing.T) {
	remote := ports.ToolkitSettings{URL: "https://toolkit.example.com"}
	toolkit := ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}}
	consented := toolkit
	consented.ConsentedAt = time.Unix(1, 0)
	qdrant := ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant}}
	for _, c := range []struct {
		name    string
		store   ports.KnowledgeStore
		toolkit ports.ToolkitSettings
		want    bool
	}{
		{"remote, no consent", toolkit, remote, true},
		{"remote, consented", consented, remote, false},
		{"remote, trusted", toolkit, ports.ToolkitSettings{URL: remote.URL, Trusted: true}, false},
		{"loopback", toolkit, ports.ToolkitSettings{}, false},
		{"another kind", qdrant, remote, false},
	} {
		if got := c.store.ToolkitConsentMissing(c.toolkit); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
