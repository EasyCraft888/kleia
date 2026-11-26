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
}

// settings validates the section: the URL, when set, is an http or https
// address.
func (t *toolkitFile) settings(add func(format string, args ...any)) ports.ToolkitSettings {
	if t == nil {
		return ports.ToolkitSettings{}
	}
	out := ports.ToolkitSettings{Trusted: t.Trusted}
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
	f := &toolkitFile{URL: strings.TrimSpace(t.URL), Trusted: t.Trusted}
	if f.URL == ports.DefaultToolkitURL {
		f.URL = ""
	}
	if *f == (toolkitFile{}) {
		return nil
	}
	return f
}
