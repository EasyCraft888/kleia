package policy_test

import (
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

func TestContaminates(t *testing.T) {
	p, err := policy.New(rules("files.read", "auto"))
	if err != nil {
		t.Fatal(err)
	}
	p, err = p.WithContamination(ports.ContaminationSettings{
		Ignored:    []ports.TaintSource{ports.SourceWebSearch},
		Exceptions: []string{"notion.*", "knowledge.search"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		tool   string
		source ports.TaintSource
		want   bool
	}{
		{"web.search", ports.SourceWebSearch, false},
		{"websearch.fetch", ports.SourceWebPage, true},
		{"notion.search", ports.SourceMCP, false},
		{"github.search", ports.SourceMCP, true},
		{"knowledge.search", ports.SourceKnowledge, false},
		{"email.read", ports.SourceEmail, true},
		{"other.tool", "", true},
	}
	for _, c := range cases {
		if got := p.Contaminates(c.tool, c.source); got != c.want {
			t.Errorf("Contaminates(%s, %s) = %v, want %v", c.tool, c.source, got, c.want)
		}
	}
	if !p.SessionWhenContaminated() {
		t.Error("session approvals are offered by default")
	}
}

// An artifact read back always contaminates (ADR 0088): no ignored source
// and no exception, even of the very tool or of every tool, spare it.
func TestArtifactAlwaysContaminates(t *testing.T) {
	everything := ports.ContaminationSettings{Ignored: ports.TaintSources(), Exceptions: []string{"files.read", "files.*"}}
	p, err := (*policy.Policy)(nil).WithContamination(everything)
	if err != nil {
		t.Fatal(err)
	}
	if p.Contaminates("files.read", ports.SourceDownloadedFile) {
		t.Fatal("the exception should spare a downloaded file")
	}
	for _, tool := range []string{"files.read", "files.search", "other.tool"} {
		if !p.Contaminates(tool, ports.SourceArtifact) {
			t.Errorf("%s: an artifact read back is spared", tool)
		}
	}
	if slices.Contains(ports.TaintSources(), ports.SourceArtifact) {
		t.Error("the artifact source is offered in the settings")
	}
}

func TestContaminationDefaults(t *testing.T) {
	var nilPolicy *policy.Policy
	if !nilPolicy.Contaminates("web.search", ports.SourceWebSearch) || !nilPolicy.SessionWhenContaminated() {
		t.Error("a nil policy keeps every source and offers session approvals")
	}
	p, err := nilPolicy.WithContamination(ports.ContaminationSettings{StrictSession: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.SessionWhenContaminated() || p.Level("notes.read").Level != policy.DefaultLevel {
		t.Error("strict session on a nil policy, default levels kept")
	}
}

func TestContaminationInvalid(t *testing.T) {
	if _, err := (*policy.Policy)(nil).WithContamination(ports.ContaminationSettings{Ignored: []ports.TaintSource{"rumours"}}); err == nil {
		t.Error("an unknown source is refused")
	}
	if _, err := (*policy.Policy)(nil).WithContamination(ports.ContaminationSettings{Ignored: []ports.TaintSource{ports.SourceArtifact}}); err == nil {
		t.Error("an artifact read back cannot be ignored")
	}
	if _, err := (*policy.Policy)(nil).WithContamination(ports.ContaminationSettings{Exceptions: []string{"Not A Pattern"}}); err == nil {
		t.Error("an invalid pattern is refused")
	}
}
