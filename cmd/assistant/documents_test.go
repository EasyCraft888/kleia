package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
)

// localToolkit builds the module "kleia_toolkit" as a fake on this
// computer: it reads every document as one page.
func localToolkit(ports.ToolkitSettings) docrouter.Module {
	return docrouter.Module{ID: ports.KleiaToolkit, Extract: func(context.Context, []byte, string) (ports.ExtractedText, error) {
		return ports.ExtractedText{Pages: []string{"page one"}}, nil
	}}
}

const docx = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

// notConfigured checks err is document_analysis.not_configured {type: t}.
func notConfigured(t *testing.T, err error, typ string) {
	t.Helper()
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.DocumentAnalysisNotConfigured || coded.Params["type"] != typ {
		t.Errorf("Extract failed with %v, want document_analysis.not_configured {type: %s}", err, typ)
	}
}

// The router follows the table of the settings, at start and on every
// change: an id that is no registered module — the "embedded" reader
// E38-18 removed — is dropped from its type, which then follows the usual
// rule; the start does not fail.
func TestDocumentAnalysisFollowsTheSettings(t *testing.T) {
	var s ports.Settings
	s.Documents.Routes = map[ports.DocumentType][]string{
		ports.DocumentPDF: {"embedded", ports.KleiaToolkit}, ports.DocumentOffice: {"embedded"},
	}
	d, err := newDocumentAnalysis(s, localToolkit)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := d.Extract(context.Background(), nil, "application/pdf"); err != nil || got.Module != ports.KleiaToolkit {
		t.Fatalf("Extract = %+v, %v, want the next module of the type", got, err)
	}
	_, err = d.Extract(context.Background(), nil, docx)
	notConfigured(t, err, "office")
	s.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentOffice: {ports.KleiaToolkit}}
	d.settingsSaved(s)
	if got, err := d.Extract(context.Background(), nil, docx); err != nil || got.Module != ports.KleiaToolkit {
		t.Errorf("Extract = %+v, %v after the change, want the toolkit", got, err)
	}
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m := d.service(store, nil).View().Modules; len(m) != 1 || m[0].ID != ports.KleiaToolkit || m[0].Remote {
		t.Errorf("the section shows the modules %+v, want the toolkit alone", m)
	}
}

// With no table, Kleia reads no document (E38-18): every type is
// document_analysis.not_configured, whatever the modules registered.
func TestDocumentAnalysisWithNoTableReadsNothing(t *testing.T) {
	d, err := newDocumentAnalysis(ports.Settings{}, localToolkit)
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Extract(context.Background(), nil, "application/pdf")
	notConfigured(t, err, "pdf")
	_, err = d.Extract(context.Background(), nil, docx)
	notConfigured(t, err, "office")
}

// The registry holds the three extra modules, and nothing else; the
// extras are remote, not configured, and read nothing until consented.
func TestDocumentAnalysisRegistersTheExtrasRemote(t *testing.T) {
	settings := func() ports.Settings { return ports.Settings{} }
	models := catalog.New(settings, nil)
	extra := append([]docrouter.Module{visionModule(settings, models, nil)}, documentModules(settings, nil, nil)...)
	d, err := newDocumentAnalysis(ports.Settings{}, nil, extra...)
	if err != nil {
		t.Fatal(err)
	}
	want := []wails.DocumentModule{
		{ID: "vision", Remote: true, State: wails.DocumentModuleNotConfigured},
		{ID: "mistral_ocr", Remote: true, State: wails.DocumentModuleNotConfigured},
		{ID: "docling", Remote: true, State: wails.DocumentModuleNotConfigured},
	}
	if len(d.registry) != len(want) {
		t.Fatalf("registry = %+v, want %+v", d.registry, want)
	}
	for i, m := range d.registry {
		if m != want[i] || d.modules[i].ID != m.ID || d.modules[i].Remote != m.Remote {
			t.Errorf("module %d = %+v (router remote %v), want %+v", i, m, d.modules[i].Remote, want[i])
		}
	}
}

// An extra module goes through the consent gate: before a date for its id,
// its route falls through to the next module.
func TestDocumentAnalysisGatesTheExtras(t *testing.T) {
	remote := docrouter.Module{
		ID:       "far",
		Supports: func(ports.DocumentType) bool { return true },
		Extract: func(context.Context, []byte, string) (ports.ExtractedText, error) {
			return ports.ExtractedText{Pages: []string{"far page"}}, nil
		},
	}
	var s ports.Settings
	s.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {"far", ports.KleiaToolkit}}
	d, err := newDocumentAnalysis(s, localToolkit, remote)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := d.Extract(context.Background(), nil, "application/pdf"); err != nil || got.Module != ports.KleiaToolkit {
		t.Fatalf("Extract = %+v, %v without consent, want the next module", got, err)
	}
	s.Documents.ConsentedAt = map[string]time.Time{"far": time.Now()}
	d.settingsSaved(s)
	if got, err := d.Extract(context.Background(), nil, "application/pdf"); err != nil || got.Module != "far" {
		t.Errorf("Extract = %+v, %v once consented, want the remote module", got, err)
	}
}

// The toolkit's module follows the toolkit endpoint of the settings, on
// every change: on loopback it is ready, not remote and reads with no
// consent; moved to another host it is remote, in the section and in the
// router at once, and reads nothing until consented; trusted, it reads
// again with no consent.
func TestDocumentAnalysisToolkitFollowsTheEndpoint(t *testing.T) {
	var hosts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hosts = append(hosts, r.Host)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","document":{"md_content":"toolkit text"}}`))
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}}}
	toolkit := func(e ports.ToolkitSettings) docrouter.Module {
		return docling.Toolkit(e, docling.Options{HTTP: client})
	}
	var s ports.Settings
	s.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {ports.KleiaToolkit}}
	d, err := newDocumentAnalysis(s, toolkit)
	if err != nil {
		t.Fatal(err)
	}
	// read checks the module that reads a PDF; "" is none: the toolkit
	// gated, the type is not configured.
	read := func(want string, remote bool) {
		t.Helper()
		got, err := d.Extract(context.Background(), nil, "application/pdf")
		if want == "" {
			notConfigured(t, err, "pdf")
		} else if err != nil || got.Module != want {
			t.Errorf("Extract = %+v, %v, want the module %s", got, err, want)
		}
		reg := d.modulesNow()
		last := reg[len(reg)-1]
		if last != (wails.DocumentModule{ID: ports.KleiaToolkit, Remote: remote, State: wails.DocumentModuleReady}) {
			t.Errorf("the section shows %+v, want kleia_toolkit ready, remote %t", last, remote)
		}
	}
	read(ports.KleiaToolkit, false)
	s.Toolkit = ports.ToolkitSettings{URL: "http://toolkit.team.example:8765"}
	d.settingsSaved(s)
	read("", true)
	s.Toolkit.Trusted = true
	d.settingsSaved(s)
	read(ports.KleiaToolkit, false)
	s.Toolkit.Trusted = false
	s.Documents.ConsentedAt = map[string]time.Time{ports.KleiaToolkit: time.Now()}
	d.settingsSaved(s)
	read(ports.KleiaToolkit, true)
	want := []string{"127.0.0.1:8765", "toolkit.team.example:8765", "toolkit.team.example:8765"}
	if fmt.Sprint(hosts) != fmt.Sprint(want) {
		t.Errorf("the toolkit was reached on %v, want %v", hosts, want)
	}
	if m := documentToolkit(ports.ToolkitSettings{}); m.ID != ports.KleiaToolkit || m.Remote {
		t.Errorf("documentToolkit = %s remote %t, want kleia_toolkit on this computer", m.ID, m.Remote)
	}
}
