package embedmodel_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/adapters/embedmodel/embedmodeltest"
)

func content() []byte { return bytes.Repeat([]byte("GGUF model bytes "), 100_000) } // 1.7 MB

func TestDownloadReportsProgressAndMovesTheFileIntoPlace(t *testing.T) {
	srv := embedmodeltest.New(content())
	defer srv.Close()
	d := embedmodel.New(t.TempDir(), nil)
	spec := srv.Spec()
	if d.Present(spec) {
		t.Fatal("present before the download")
	}
	var seen []embedmodel.Progress
	path, err := d.Ensure(context.Background(), spec, func(p embedmodel.Progress) { seen = append(seen, p) })
	if err != nil {
		t.Fatal(err)
	}
	if path != d.Path(spec) || !d.Present(spec) {
		t.Fatalf("path %s", path)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, srv.Content) {
		t.Fatal("content differs")
	}
	if _, err := os.Stat(path + ".part"); !errors.Is(err, os.ErrNotExist) {
		t.Error("the temporary file is left")
	}
	if len(seen) < 3 || seen[0].Done != 0 || seen[len(seen)-1] != (embedmodel.Progress{Done: spec.Size, Total: spec.Size}) {
		t.Fatalf("progress %v", seen)
	}
	for i := 1; i < len(seen); i++ {
		if seen[i].Done < seen[i-1].Done {
			t.Fatalf("progress goes back: %v", seen)
		}
	}
	// Checked once: a second call neither downloads nor reports.
	if _, err := d.Ensure(context.Background(), spec, func(embedmodel.Progress) { t.Error("reported again") }); err != nil {
		t.Fatal(err)
	}
	if n := len(srv.Ranges()); n != 1 {
		t.Errorf("%d requests", n)
	}
	// A new Downloader checks the file in place without downloading it.
	if _, err := embedmodel.New(filepath.Dir(path), nil).Ensure(context.Background(), spec, nil); err != nil || len(srv.Ranges()) != 1 {
		t.Fatalf("file in place: %v, %d requests", err, len(srv.Ranges()))
	}
}

func TestDownloadResumesAfterAnInterruption(t *testing.T) {
	srv := embedmodeltest.New(content())
	defer srv.Close()
	dir := t.TempDir()
	spec := srv.Spec()
	srv.CutAfter(500_000)
	if _, err := embedmodel.New(dir, nil).Ensure(context.Background(), spec, nil); !errors.Is(err, embedmodel.ErrUnavailable) {
		t.Fatalf("interrupted download: %v", err)
	}
	d := embedmodel.New(dir, nil)
	if d.Present(spec) {
		t.Fatal("a partial file is in place")
	}
	info, err := os.Stat(d.Path(spec) + ".part")
	if err != nil || info.Size() != 500_000 {
		t.Fatalf("partial file: %v %v", info, err)
	}
	var first embedmodel.Progress
	if _, err := d.Ensure(context.Background(), spec, func(p embedmodel.Progress) {
		if first.Total == 0 {
			first = p
		}
	}); err != nil {
		t.Fatal(err)
	}
	if r := srv.Ranges(); len(r) != 2 || r[1] != "bytes=500000-" {
		t.Fatalf("ranges %q", r)
	}
	if first.Done != 500_000 {
		t.Errorf("first progress %+v", first)
	}
	if got, _ := os.ReadFile(d.Path(spec)); !bytes.Equal(got, srv.Content) {
		t.Fatal("resumed content differs")
	}
}

func TestDownloadRestartsWhenTheServerIgnoresTheRange(t *testing.T) {
	srv := embedmodeltest.New(content())
	defer srv.Close()
	dir := t.TempDir()
	spec := srv.Spec()
	if err := os.WriteFile(filepath.Join(dir, spec.File+".part"), []byte("GGUF model"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.IgnoreRange()
	path, err := embedmodel.New(dir, nil).Ensure(context.Background(), spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, srv.Content) {
		t.Fatal("content differs")
	}
}

func TestACorruptedFileIsNeverUsed(t *testing.T) {
	srv := embedmodeltest.New(content())
	defer srv.Close()
	dir := t.TempDir()
	spec := srv.Spec()
	spec.SHA256 = strings.Repeat("0", 64)
	d := embedmodel.New(dir, nil)
	if _, err := d.Ensure(context.Background(), spec, nil); !errors.Is(err, embedmodel.ErrCorrupted) {
		t.Fatalf("wrong checksum: %v", err)
	}
	if d.Present(spec) {
		t.Fatal("a corrupted file is in place")
	}
	if _, err := os.Stat(d.Path(spec) + ".part"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the corrupted part is kept")
	}

	// A file in place that does not match is downloaded again.
	spec = srv.Spec()
	if err := os.WriteFile(d.Path(spec), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	path, err := d.Ensure(context.Background(), spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, srv.Content) {
		t.Fatal("not downloaded again")
	}
}

func TestAPartLongerThanTheFileStartsAgain(t *testing.T) {
	srv := embedmodeltest.New([]byte("small model"))
	defer srv.Close()
	dir := t.TempDir()
	spec := srv.Spec()
	if err := os.WriteFile(filepath.Join(dir, spec.File+".part"), []byte("a part longer than the file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := embedmodel.New(dir, nil).Ensure(context.Background(), spec, nil); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadFailures(t *testing.T) {
	srv := embedmodeltest.New(content())
	spec := srv.Spec()
	srv.Fail(http.StatusNotFound)
	if _, err := embedmodel.New(t.TempDir(), nil).Ensure(context.Background(), spec, nil); !errors.Is(err, embedmodel.ErrUnavailable) {
		t.Fatalf("404: %v", err)
	}
	srv.Close()
	if _, err := embedmodel.New(t.TempDir(), nil).Ensure(context.Background(), spec, nil); !errors.Is(err, embedmodel.ErrUnavailable) {
		t.Fatalf("no server: %v", err)
	}
	spec.URL = "::bad"
	if _, err := embedmodel.New(t.TempDir(), nil).Ensure(context.Background(), spec, nil); !errors.Is(err, embedmodel.ErrUnavailable) {
		t.Fatalf("bad URL: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := embedmodel.New(t.TempDir(), nil).Ensure(ctx, srv.Spec(), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	file := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(file, nil, 0o600)
	if _, err := embedmodel.New(filepath.Join(file, "models"), nil).Ensure(context.Background(), spec, nil); err == nil {
		t.Fatal("a models folder under a file")
	}
}

func TestGraniteIsPinned(t *testing.T) {
	g := embedmodel.Granite
	if !strings.Contains(g.URL, "/resolve/4413a1d4c63ed0aeda030202ad982a613a91f9ea/") || len(g.SHA256) != 64 ||
		g.Dimensions != 768 || g.Size <= 0 || g.File == "" || g.ID == "" {
		t.Errorf("spec %+v", g)
	}
}

// within fails the test if ensure takes longer than d.
func within(t *testing.T, d time.Duration, what string, ensure func() error) error {
	t.Helper()
	got := make(chan error, 1)
	go func() { got <- ensure() }()
	select {
	case err := <-got:
		return err
	case <-time.After(d):
		t.Fatalf("%s: still waiting after %s", what, d)
		return nil
	}
}

// waitPart waits until the partial file holds n bytes.
func waitPart(t *testing.T, d *embedmodel.Downloader, spec embedmodel.Spec, n int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if info, err := os.Stat(d.Path(spec) + ".part"); err == nil && info.Size() == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no partial file of %d bytes", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAStalledDownloadFailsAndResumes(t *testing.T) {
	srv := embedmodeltest.New(content())
	defer srv.Close()
	dir := t.TempDir()
	spec := srv.Spec()
	srv.StallAfter(500_000)
	d := embedmodel.New(dir, nil)
	d.SetIdleTimeout(200 * time.Millisecond)
	err := within(t, 5*time.Second, "stalled download", func() error {
		_, err := d.Ensure(context.Background(), spec, nil)
		return err
	})
	if !errors.Is(err, embedmodel.ErrUnavailable) || errors.Is(err, context.Canceled) {
		t.Fatalf("stalled download: %v", err)
	}
	if _, err := d.Ensure(context.Background(), spec, nil); err != nil {
		t.Fatal(err)
	}
	if r := srv.Ranges(); len(r) != 2 || r[1] != "bytes=500000-" {
		t.Fatalf("ranges %q", r)
	}
}

func TestAWaiterThatLeavesDoesNotStopTheDownload(t *testing.T) {
	srv := embedmodeltest.New(content())
	defer srv.Close()
	spec := srv.Spec()
	srv.StallAfter(500_000)
	d := embedmodel.New(t.TempDir(), nil)
	first := make(chan error, 1)
	go func() {
		_, err := d.Ensure(context.Background(), spec, nil)
		first <- err
	}()
	waitPart(t, d, spec, 500_000)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := within(t, time.Second, "cancelled waiter", func() error {
		_, err := d.Ensure(ctx, spec, nil)
		return err
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled waiter: %v", err)
	}
	// One that joins and leaves while the download runs does not stop it.
	ctx, cancel = context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := d.Ensure(ctx, spec, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiter that leaves: %v", err)
	}
	srv.Resume()
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if n := len(srv.Ranges()); n != 1 {
		t.Errorf("%d requests", n)
	}
}

func TestADownloadEveryCallerLeftStopsAndResumes(t *testing.T) {
	srv := embedmodeltest.New(content())
	defer srv.Close()
	spec := srv.Spec()
	srv.StallAfter(500_000)
	d := embedmodel.New(t.TempDir(), nil)
	ctx, cancel := context.WithCancel(context.Background())
	left := make(chan error, 1)
	go func() {
		_, err := d.Ensure(ctx, spec, nil)
		left <- err
	}()
	waitPart(t, d, spec, 500_000)
	cancel()
	if err := <-left; !errors.Is(err, context.Canceled) {
		t.Fatalf("caller that left: %v", err)
	}
	// The next caller waits for the stopped download, then resumes it.
	if _, err := d.Ensure(context.Background(), spec, nil); err != nil {
		t.Fatal(err)
	}
	if r := srv.Ranges(); len(r) != 2 || r[1] != "bytes=500000-" {
		t.Fatalf("ranges %q", r)
	}
}
