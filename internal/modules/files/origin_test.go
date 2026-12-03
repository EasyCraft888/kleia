package files

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// fakeOrigins says which paths have a record and whether their reading
// contaminates, or fails; like artifact.Origins, it reads the content of a
// file with a record only, and keeps what it read.
type fakeOrigins struct {
	contaminating map[string]bool
	err           error
	read          map[string]string
}

func (origins *fakeOrigins) Contaminating(_ context.Context, path string, content func() ([]byte, error)) (bool, error) {
	if origins.err != nil {
		return true, origins.err
	}
	contaminating, recorded := origins.contaminating[path]
	if !recorded {
		return false, nil
	}
	data, err := content()
	if err != nil {
		return true, err
	}
	if origins.read == nil {
		origins.read = map[string]string{}
	}
	origins.read[path] = string(data)
	return contaminating, nil
}

func raisesArtifact(result command.Result) bool {
	return result.Untrusted && result.Contaminates && slices.Equal(result.Output.Sources, []ports.TaintSource{ports.SourceArtifact})
}

func TestReadOfAContaminatingArtifactRaisesItsSource(t *testing.T) {
	f := newFixture(t)
	page := f.write(t, "Kleia/budget.html", "<h1>Budget</h1>")
	f.write(t, "notes.txt", "plain")
	origins := &fakeOrigins{contaminating: map[string]bool{page: true}}
	f.deps.Origins = origins
	result, out := f.read(t, `{"path":"Kleia/budget.html"}`)
	if !raisesArtifact(result) || result.Output.External || out.Content != "<h1>Budget</h1>" {
		t.Errorf("%+v %+v", result, out)
	}
	if origins.read[page] != "<h1>Budget</h1>" {
		t.Errorf("read %q", origins.read[page])
	}
	if result, _ := f.read(t, `{"path":"notes.txt"}`); result.Untrusted || result.Output.Sources != nil {
		t.Errorf("a file that is no artifact: %+v", result)
	}
	if _, read := origins.read[filepath.Join(f.root, "notes.txt")]; read || len(origins.read) != 1 {
		t.Errorf("a file with no record was read again: %v", origins.read)
	}
}

func TestReadOfAnArtifactWhoseOriginCannotBeReadContaminates(t *testing.T) {
	f := newFixture(t)
	f.write(t, "budget.html", "<h1>Budget</h1>")
	f.deps.Origins = &fakeOrigins{err: errors.New("database locked")}
	if result, _ := f.read(t, `{"path":"budget.html"}`); !raisesArtifact(result) {
		t.Errorf("%+v", result)
	}
}

func TestArtifactSourcesOfAFileGoneContaminate(t *testing.T) {
	f := newFixture(t)
	gone := filepath.Join(f.root, "gone.html")
	f.deps.Origins = &fakeOrigins{contaminating: map[string]bool{gone: false}}
	if sources := f.deps.artifactSources(context.Background(), gone); !slices.Equal(sources, []ports.TaintSource{ports.SourceArtifact}) {
		t.Errorf("a recorded file that cannot be read again: %v", sources)
	}
	f.deps.Origins = &fakeOrigins{}
	if sources := f.deps.artifactSources(context.Background(), gone); sources != nil {
		t.Errorf("a file with no record: %v", sources)
	}
	if sources := (Deps{}).artifactSources(context.Background(), filepath.Join(f.root, "gone.html")); sources != nil {
		t.Errorf("no origins: %v", sources)
	}
}

func TestContentMatchInAContaminatingArtifactRaisesItsSource(t *testing.T) {
	f := newFixture(t)
	page := f.write(t, "Kleia/budget.html", "<p>Rent 900</p>\n<p>Rent 950</p>")
	f.write(t, "notes.txt", "Rent 900")
	f.deps.Origins = &fakeOrigins{contaminating: map[string]bool{page: true}}
	if result, _ := f.search(t, `{"content":"Rent"}`); !raisesArtifact(result) {
		t.Errorf("%+v", result)
	}
	if result, out := f.search(t, `{"content":"Rent","name":"*.html","limit":1}`); !raisesArtifact(result) || len(out) != 1 {
		t.Errorf("the limit reached at the artifact: %+v", result)
	}
	if result, _ := f.search(t, `{"name":"budget.html"}`); result.Untrusted {
		t.Errorf("a name match carries no content: %+v", result)
	}
	if result, _ := f.search(t, `{"content":"Rent","name":"notes.txt"}`); result.Untrusted {
		t.Errorf("a match in a file that is no artifact: %+v", result)
	}
}
