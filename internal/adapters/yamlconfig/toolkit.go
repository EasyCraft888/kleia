package yamlconfig

import (
	"net/url"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// toolkitFile is the endpoint of the Kleia toolkit (ADR 0065); absent is
// the self-hosted stack on its default URL.
type toolkitFile struct {
	URL     string `yaml:"url,omitempty"`
	Trusted bool   `yaml:"trusted,omitempty"`
	// APIKey is the keychain reference of the gateway's key (ADR 0084),
	// never the key.
	APIKey string `yaml:"api_key,omitempty"`
	// APIKeyFor is the address the key was saved for: it is sent there
	// only.
	APIKeyFor string `yaml:"api_key_for,omitempty"`
}

// settings validates the section: the URL, when set, is an http or https
// address; api_key, when set, a keychain reference under
// ports.ToolkitKeyRefPrefix, the only ones the toolkit section writes or
// deletes (ADR 0084).
func (t *toolkitFile) settings(add func(format string, args ...any)) ports.ToolkitSettings {
	if t == nil {
		return ports.ToolkitSettings{}
	}
	out := ports.ToolkitSettings{Trusted: t.Trusted, APIKey: ports.SecretRef(t.APIKey), APIKeyFor: t.APIKeyFor}
	switch {
	case t.APIKey == "":
	case !out.APIKey.Valid():
		add("toolkit.api_key must be a reference to the keyring (e.g. " + ports.ToolkitKeyRefPrefix + "/<host>), never the key itself")
	case !ports.IsToolkitKeyRef(out.APIKey):
		add("toolkit.api_key must be a reference under " + ports.ToolkitKeyRefPrefix + "/, the toolkit's own keys")
	}
	if raw := strings.TrimSpace(t.URL); raw != "" {
		if u, err := url.Parse(raw); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			add("toolkit.url: an http or https address is required")
		} else {
			out.URL = raw
		}
	}
	return out
}

func toolkitToFile(t ports.ToolkitSettings) *toolkitFile {
	f := &toolkitFile{URL: strings.TrimSpace(t.URL), Trusted: t.Trusted, APIKey: string(t.APIKey)}
	if t.APIKey != "" {
		f.APIKeyFor = t.APIKeyFor
	}
	if f.URL == ports.DefaultToolkitURL {
		f.URL = ""
	}
	if *f == (toolkitFile{}) {
		return nil
	}
	return f
}
