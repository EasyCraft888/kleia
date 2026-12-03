package artifact_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/ports"
)

// recordStore is an ArtifactStore of one record by path, or of one error.
type recordStore struct {
	ports.ArtifactStore
	records map[string]ports.Artifact
	err     error
}

func (store recordStore) ArtifactByPath(_ context.Context, path string) (ports.Artifact, error) {
	if store.err != nil {
		return ports.Artifact{}, store.err
	}
	record, ok := store.records[path]
	if !ok {
		return ports.Artifact{}, ports.ErrArtifactNotFound
	}
	return record, nil
}

// counted is a content that counts its reads.
type counted struct {
	data  []byte
	err   error
	reads int
}

func (content *counted) read() ([]byte, error) {
	content.reads++
	return content.data, content.err
}

func TestOriginsContaminating(t *testing.T) {
	page := []byte("<h1>Budget</h1>")
	store := recordStore{records: map[string]ports.Artifact{
		"/clean.html":        {Path: "/clean.html", Hash: artifact.Hash(page)},
		"/contaminated.html": {Path: "/contaminated.html", Hash: artifact.Hash(page), Contaminated: true},
		"/edited.html":       {Path: "/edited.html", Hash: artifact.Hash([]byte("<h1>Before</h1>"))},
	}}
	origins := artifact.NewOrigins(store)
	for _, test := range []struct {
		path  string
		want  bool
		reads int
	}{
		{"/notes.txt", false, 0},
		{"/clean.html", false, 1},
		{"/contaminated.html", true, 0},
		{"/edited.html", true, 1},
	} {
		content := &counted{data: page}
		got, err := origins.Contaminating(context.Background(), test.path, content.read)
		if err != nil || got != test.want || content.reads != test.reads {
			t.Errorf("%s: %v %v, %d reads; want %v, %d reads", test.path, got, err, content.reads, test.want, test.reads)
		}
	}
}

func TestOriginsFailClosed(t *testing.T) {
	failure := errors.New("database locked")
	content := &counted{data: []byte("<p>x</p>")}
	got, err := artifact.NewOrigins(recordStore{err: failure}).Contaminating(context.Background(), "/page.html", content.read)
	if !got || !errors.Is(err, failure) || content.reads != 0 {
		t.Errorf("an unreadable record: %v %v, %d reads; want it contaminating with its error", got, err, content.reads)
	}
	unreadable := errors.New("permission denied")
	store := recordStore{records: map[string]ports.Artifact{"/page.html": {Path: "/page.html", Hash: artifact.Hash(nil)}}}
	got, err = artifact.NewOrigins(store).Contaminating(context.Background(), "/page.html", (&counted{err: unreadable}).read)
	if !got || !errors.Is(err, unreadable) {
		t.Errorf("an unreadable content: %v %v, want it contaminating with its error", got, err)
	}
	var _ ports.ArtifactOrigins = artifact.NewOrigins(store)
}

func TestOriginOf(t *testing.T) {
	hash := artifact.Hash([]byte("<h1>Budget</h1>"))
	other := artifact.Hash([]byte("<h1>Before</h1>"))
	failure := errors.New("database locked")
	for _, test := range []struct {
		name          string
		record        ports.Artifact
		lookupErr     error
		hash          string
		want          artifact.Origin
		contaminating bool
	}{
		{"no record", ports.Artifact{}, ports.ErrArtifactNotFound, hash, artifact.OriginNotArtifact, false},
		{"an unreadable record", ports.Artifact{}, failure, hash, artifact.OriginUnknown, true},
		{"clean", ports.Artifact{Hash: hash}, nil, hash, artifact.OriginClean, false},
		{"contaminated", ports.Artifact{Hash: hash, Contaminated: true}, nil, hash, artifact.OriginContaminated, true},
		{"changed outside Kleia", ports.Artifact{Hash: other}, nil, hash, artifact.OriginUnknown, true},
		{"contaminated, changed outside Kleia", ports.Artifact{Hash: other, Contaminated: true}, nil, hash, artifact.OriginUnknown, true},
	} {
		got := artifact.OriginOf(test.record, test.lookupErr, test.hash)
		if got != test.want || got.Contaminating() != test.contaminating {
			t.Errorf("%s: %v (contaminating %v), want %v (contaminating %v)",
				test.name, got, got.Contaminating(), test.want, test.contaminating)
		}
	}
}
