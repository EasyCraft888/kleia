package acceptance_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/ports"
)

// Docling steps (E38-8): the module "docling", reached through its seam
// (docling_seam_test.go), asked for the text of a document through the
// router, on the document analysis world. docling-serve is an httptest
// server on this machine that replays, in order, the hand-written cassettes
// of internal/adapters/docling/testdata and keeps what each request
// carried. No network.

// doclingCassettes is where docling-serve's answers are.
var doclingCassettes = filepath.Join("..", "adapters", "docling", "testdata", "handwritten")

// doclingSilence is the answer of a server that never answers.
const doclingSilence = "silence"

// doclingModuleID is the id of the docling module in the routing table.
const doclingModuleID = "docling"

// doclingKeyRef is the keychain reference of docling-serve's key.
const doclingKeyRef ports.SecretRef = "docling"

// doclingRequest is what one request to docling-serve carried.
type doclingRequest struct {
	method, path, apiKey string
	host                 string
	fields               map[string][]string
	fileName             string
	fileSum              [sha256.Size]byte
	files                int
	formErr              error
}

// doclingFake is docling-serve: request i gets the cassette i.
type doclingFake struct {
	srv *httptest.Server

	mu       sync.Mutex
	answers  []string
	requests []doclingRequest
}

func newDoclingFake() *doclingFake {
	f := &doclingFake{}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

func (f *doclingFake) received() []doclingRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]doclingRequest(nil), f.requests...)
}

func (f *doclingFake) serve(w http.ResponseWriter, r *http.Request) {
	req := readDoclingRequest(r)
	f.mu.Lock()
	f.requests = append(f.requests, req)
	n := len(f.requests)
	var answer string
	if n <= len(f.answers) {
		answer = f.answers[n-1]
	}
	f.mu.Unlock()
	switch answer {
	case "":
		http.Error(w, "docling-serve: no answer left for the request "+strconv.Itoa(n)+" (a retry?)", http.StatusTeapot)
		return
	case doclingSilence:
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
		return
	}
	resp, err := (&cassette.Transport{Path: filepath.Join(doclingCassettes, answer+".cassette")}).RoundTrip(r)
	if err != nil {
		http.Error(w, "docling-serve: "+err.Error(), http.StatusTeapot)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// readDoclingRequest reads the multipart form of a conversion request.
func readDoclingRequest(r *http.Request) doclingRequest {
	req := doclingRequest{method: r.Method, path: r.URL.Path, apiKey: r.Header.Get("X-Api-Key"), host: r.Host, fields: map[string][]string{}}
	mr, err := r.MultipartReader()
	if err != nil {
		req.formErr = fmt.Errorf("the request is not a multipart form: %w", err)
		return req
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return req
		}
		if err != nil {
			req.formErr = fmt.Errorf("reading the form: %w", err)
			return req
		}
		data, err := io.ReadAll(part)
		if err != nil {
			req.formErr = fmt.Errorf("reading the form: %w", err)
			return req
		}
		if part.FormName() == "files" {
			req.files++
			req.fileName, req.fileSum = part.FileName(), sha256.Sum256(data)
			continue
		}
		req.fields[part.FormName()] = append(req.fields[part.FormName()], string(data))
	}
}

// doclingKeychain is the keychain of the scenarios.
type doclingKeychain map[ports.SecretRef]string

func (k doclingKeychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := k[ref]; ok {
		return v, nil
	}
	return "", fmt.Errorf("keychain %q: %w", ref, ports.ErrSecretNotFound)
}

// doclingWorld is the docling part of the document analysis world.
type doclingWorld struct {
	fake     *doclingFake
	rig      doclingRig
	keychain doclingKeychain

	leaves    bool
	leavesErr error
	judged    bool
}

// rigged is the rig as the scenario left it, with its keychain.
func (d *doclingWorld) rigged() doclingRig {
	rig := d.rig
	rig.secrets = d.keychain
	return rig
}

// doclingDocumentRouter is the router of the scenario when it holds the
// module "docling": the real module, the other modules fakes.
func (w *docWorld) doclingDocumentRouter() (ports.TextExtractor, error) {
	modules := make([]sceneModule, 0, len(w.order))
	for _, id := range w.order {
		if id == doclingModuleID {
			continue
		}
		modules = append(modules, w.modules[id])
	}
	return doclingRouter(w.table, w.docling.rigged(), modules)
}

// mib is n MiB.
func mib(n int64) int64 { return n << 20 }

// generatedPDF is a PDF of size bytes: a header, then padding.
func generatedPDF(size int64) []byte {
	head := []byte("%PDF-1.7\n")
	if size <= int64(len(head)) {
		return head[:size]
	}
	return append(head, bytes.Repeat([]byte{' '}, int(size)-len(head))...)
}

// doclingSteps are the steps of the docling module, on the document
// analysis world.
func doclingSteps(sc *godog.ScenarioContext, world func() *docWorld) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w := world(); w != nil && w.docling != nil && w.docling.fake != nil {
			w.docling.fake.srv.Close()
		}
		return ctx, nil
	})
	docling := func() (*doclingWorld, error) {
		w := world()
		if w.docling == nil {
			return nil, errors.New("no docling-serve in the scenario")
		}
		return w.docling, nil
	}

	// The endpoint.
	step(sc, `^docling-serve runs on this machine, with its API key "([^"]+)" in the keychain$`, func(key string) {
		fake := newDoclingFake()
		world().docling = &doclingWorld{
			fake:     fake,
			keychain: doclingKeychain{doclingKeyRef: key},
			rig:      doclingRig{url: fake.srv.URL, apiKey: doclingKeyRef, client: fake.srv.Client()},
		}
	})
	step(sc, `^the docling module waits at most (\d+) seconds? for an answer$`, func(seconds int) error {
		d, err := docling()
		if err != nil {
			return err
		}
		d.rig.timeout = time.Duration(seconds) * time.Second
		return nil
	})
	step(sc, `^the docling module takes documents of at most (\d+) MiB$`, func(n int64) error {
		d, err := docling()
		if err != nil {
			return err
		}
		d.rig.maxBytes = mib(n)
		return nil
	})
	step(sc, `^the docling endpoint has no address$`, func() error {
		d, err := docling()
		if err != nil {
			return err
		}
		d.rig.url = ""
		return nil
	})
	step(sc, `^the docling endpoint is at "([^"]+)"$`, func(url string) error {
		d, err := docling()
		if err != nil {
			return err
		}
		d.rig.url = url
		return nil
	})
	step(sc, `^the API key of docling-serve is not in the keychain$`, func() error {
		d, err := docling()
		if err != nil {
			return err
		}
		delete(d.keychain, doclingKeyRef)
		return nil
	})
	step(sc, `^nothing answers at the address of docling-serve$`, func() error {
		d, err := docling()
		if err != nil {
			return err
		}
		addr, err := closedAddress()
		if err != nil {
			return err
		}
		d.rig.url = "http://" + addr
		return nil
	})
	step(sc, `^docling-serve answers in order:$`, func(table *godog.Table) error {
		d, err := docling()
		if err != nil {
			return err
		}
		for i, row := range table.Rows {
			if i == 0 {
				continue // the header
			}
			answer := row.Cells[0].Value
			if answer != doclingSilence {
				if _, err := os.Stat(filepath.Join(doclingCassettes, answer+".cassette")); err != nil {
					return fmt.Errorf("no cassette %q: %w", answer, err)
				}
			}
			d.fake.answers = append(d.fake.answers, answer)
		}
		return nil
	})

	// The reader.
	step(sc, `^a reader asks for the text of a PDF of (\d+) (KiB|MiB)$`, func(ctx context.Context, n int64, unit string) error {
		size := n << 10
		if unit == "MiB" {
			size = mib(n)
		}
		return world().ask(ctx, generatedPDF(size), "application/pdf")
	})

	// What docling-serve received.
	step(sc, `^docling-serve received (\d+) requests? at "([^"]+)", with the API key "([^"]+)"$`, func(n int, path, key string) error {
		d, err := docling()
		if err != nil {
			return err
		}
		got := d.fake.received()
		if len(got) != n {
			return fmt.Errorf("docling-serve received %d requests, want %d", len(got), n)
		}
		for i, r := range got {
			if r.method != http.MethodPost || r.path != path {
				return fmt.Errorf("request %d: %s %s, want POST %s", i+1, r.method, r.path, path)
			}
			if r.apiKey != key {
				return fmt.Errorf("request %d: the API key %q, want %q", i+1, r.apiKey, key)
			}
		}
		return nil
	})
	step(sc, `^the request carried the bytes of "([^"]+)" as they are, as a "([^"]+)" file, asking for Markdown with OCR$`, func(name, ext string) error {
		d, err := docling()
		if err != nil {
			return err
		}
		got := d.fake.received()
		if len(got) != 1 {
			return fmt.Errorf("docling-serve received %d requests, want 1", len(got))
		}
		data, err := os.ReadFile(filepath.Join(testDocuments, name))
		if err != nil {
			return err
		}
		return conversionRequest(got[0], data, name, ext)
	})
	step(sc, `^nothing reached docling-serve$`, func() error {
		d, err := docling()
		if err != nil {
			return err
		}
		if !world().read {
			return errors.New("no document was read")
		}
		if got := d.fake.received(); len(got) > 0 {
			return fmt.Errorf("docling-serve received %d requests", len(got))
		}
		return nil
	})

	// The consent rule.
	step(sc, `^Kleia checks where a document sent to "([^"]+)" goes, the endpoint being (trusted|not trusted)$`, func(url, trust string) error {
		d, err := docling()
		if err != nil {
			return err
		}
		d.leaves, d.leavesErr = endpointLeavesMachine(url, trust == "trusted")
		d.judged = true
		return nil
	})
	step(sc, `^the document (leaves|stays on) the machine$`, func(verdict string) error {
		d, err := docling()
		if err != nil {
			return err
		}
		if !d.judged {
			return errors.New("nothing was checked")
		}
		if d.leavesErr != nil {
			return fmt.Errorf("the check failed: %w", d.leavesErr)
		}
		if want := verdict == "leaves"; d.leaves != want {
			return fmt.Errorf("leaves the machine: %t, want %t", d.leaves, want)
		}
		return nil
	})
}

// conversionRequest checks a conversion request: one file, of extension
// ext, holding data as it is (data nil: any bytes; name names them),
// asking for Markdown with OCR and the images as placeholders.
func conversionRequest(r doclingRequest, data []byte, name, ext string) error {
	if r.formErr != nil {
		return r.formErr
	}
	if r.files != 1 || (data != nil && r.fileSum != sha256.Sum256(data)) {
		return fmt.Errorf("the form holds %d files %q, want the bytes of %s alone", r.files, r.fileName, name)
	}
	if !strings.HasSuffix(r.fileName, "."+ext) {
		return fmt.Errorf("the file is named %q, want a %q file", r.fileName, ext)
	}
	if f := fmt.Sprint(r.fields["to_formats"]); f != "[md]" {
		return fmt.Errorf("the request asked for the formats %s, want [md]", f)
	}
	if o := fmt.Sprint(r.fields["do_ocr"]); o != "[true]" {
		return fmt.Errorf("the request asked for OCR %s, want [true]", o)
	}
	if m := fmt.Sprint(r.fields["image_export_mode"]); m != "[placeholder]" {
		return fmt.Errorf("the request asked for the images as %s, want [placeholder]", m)
	}
	return nil
}
