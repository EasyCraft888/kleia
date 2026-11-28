package toolkitgrpc_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// The job flow's edges, against a scripted gateway; the flow end to end
// runs in the acceptance scenarios (features/documents/toolkit-jobs.feature).

// scripted is a gateway whose answers each test writes. Its Toolkit.Info
// serves the revision the client requires (E45-6), unrecorded.
type scripted struct {
	toolkitpb.UnimplementedToolkitServer
	toolkitpb.UnimplementedUploadsServer
	toolkitpb.UnimplementedDocumentsServer
	toolkitpb.UnimplementedJobsServer

	mu      sync.Mutex
	calls   []string
	begin   func() (*toolkitpb.BeginResponse, error)
	appendf func(*toolkitpb.AppendRequest) (*toolkitpb.AppendResponse, error)
	status  func() (*toolkitpb.StatusResponse, error)
	submit  func(*toolkitpb.DocumentsSubmitRequest) error
	watch   func(*toolkitpb.WatchRequest, toolkitpb.Jobs_WatchServer) error
}

func (s *scripted) called(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, name)
}

func (s *scripted) count(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		if c == name {
			n++
		}
	}
	return n
}

func (s *scripted) Info(context.Context, *toolkitpb.InfoRequest) (*toolkitpb.InfoResponse, error) {
	return &toolkitpb.InfoResponse{ApiRevision: toolkitgrpc.RequiredAPIRevision}, nil
}

func (s *scripted) Begin(context.Context, *toolkitpb.BeginRequest) (*toolkitpb.BeginResponse, error) {
	s.called("Begin")
	if s.begin != nil {
		return s.begin()
	}
	return &toolkitpb.BeginResponse{UploadId: "u"}, nil
}

func (s *scripted) Append(_ context.Context, r *toolkitpb.AppendRequest) (*toolkitpb.AppendResponse, error) {
	s.called("Append")
	if s.appendf != nil {
		return s.appendf(r)
	}
	end := r.GetOffset() + uint64(len(r.GetChunk()))
	return &toolkitpb.AppendResponse{Offset: end}, nil
}

func (s *scripted) Status(context.Context, *toolkitpb.StatusRequest) (*toolkitpb.StatusResponse, error) {
	s.called("Status")
	return s.status()
}

func (s *scripted) Abort(context.Context, *toolkitpb.AbortRequest) (*toolkitpb.AbortResponse, error) {
	s.called("Abort")
	return &toolkitpb.AbortResponse{}, nil
}

func (s *scripted) Submit(_ context.Context, r *toolkitpb.DocumentsSubmitRequest) (*toolkitpb.DocumentsSubmitResponse, error) {
	s.called("Submit")
	if s.submit != nil {
		if err := s.submit(r); err != nil {
			return nil, err
		}
	}
	return &toolkitpb.DocumentsSubmitResponse{}, nil
}

func (s *scripted) Watch(r *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
	s.called("Watch")
	if s.watch != nil {
		return s.watch(r, stream)
	}
	return stream.Send(&toolkitpb.WatchResponse{Cursor: "1", Event: &toolkitpb.WatchResponse_Document{Document: &toolkitpb.ExtractedText{Text: "text"}}})
}

func (s *scripted) Cancel(context.Context, *toolkitpb.CancelRequest) (*toolkitpb.CancelResponse, error) {
	s.called("Cancel")
	return &toolkitpb.CancelResponse{}, nil
}

func (s *scripted) Ack(context.Context, *toolkitpb.AckRequest) (*toolkitpb.AckResponse, error) {
	s.called("Ack")
	return &toolkitpb.AckResponse{}, nil
}

// fast are job options for tests: millisecond retries.
var fast = toolkitgrpc.JobOptions{ChunkBytes: 4, Silence: 2 * time.Second, Backoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond}

// module is the document module of a client reaching s.
func module(t *testing.T, s *scripted, o toolkitgrpc.JobOptions) func(context.Context, []byte, string) (ports.ExtractedText, error) {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	toolkitpb.RegisterToolkitServer(srv, s)
	toolkitpb.RegisterUploadsServer(srv, s)
	toolkitpb.RegisterDocumentsServer(srv, s)
	toolkitpb.RegisterJobsServer(srv, s)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	c := toolkitgrpc.New(toolkitgrpc.Options{Jobs: o, Dialer: func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }})
	t.Cleanup(func() { _ = c.Close() })
	return c.DocumentModule(ports.ToolkitSettings{}).Extract
}

// failure is err as the gateway sends it.
func failure(err error) error { return wire.ToStatus(err).Err() }

func TestTheModule(t *testing.T) {
	c := toolkitgrpc.New(toolkitgrpc.Options{})
	m := c.DocumentModule(ports.ToolkitSettings{URL: "https://toolkit.example.org"})
	if m.ID != ports.KleiaToolkit || !m.Remote || !m.Supports(ports.DocumentEbook) || !m.Supports(ports.DocumentImage) || m.Supports(ports.DocumentOther) {
		t.Errorf("module %+v", m)
	}
}

func TestAnUploadResumesAfterATransportFailure(t *testing.T) {
	s := &scripted{}
	lost := 0
	s.appendf = func(r *toolkitpb.AppendRequest) (*toolkitpb.AppendResponse, error) {
		if r.GetOffset() == 4 && lost < 2 {
			lost++
			return nil, status.Error(codes.Unavailable, "gone")
		}
		return &toolkitpb.AppendResponse{Offset: r.GetOffset() + uint64(len(r.GetChunk()))}, nil
	}
	statuses := 0
	s.status = func() (*toolkitpb.StatusResponse, error) {
		statuses++
		if statuses == 1 {
			return nil, status.Error(codes.Unavailable, "still gone")
		}
		return &toolkitpb.StatusResponse{Offset: 4}, nil
	}
	text, err := module(t, s, fast)(context.Background(), []byte("0123456789"), "application/pdf")
	if err != nil || text.Text != "text" {
		t.Fatalf("read %+v, %v", text, err)
	}
	if s.count("Ack") != 1 || s.count("Status") != 2 {
		t.Errorf("calls %v", s.calls)
	}
}

func TestAnOffsetPastTheConfirmedOneAsksTheStatus(t *testing.T) {
	s := &scripted{}
	first := true
	s.appendf = func(r *toolkitpb.AppendRequest) (*toolkitpb.AppendResponse, error) {
		if first {
			first = false
			return nil, failure(gateway.ErrUploadOffset)
		}
		return &toolkitpb.AppendResponse{Offset: r.GetOffset() + uint64(len(r.GetChunk()))}, nil
	}
	s.status = func() (*toolkitpb.StatusResponse, error) { return &toolkitpb.StatusResponse{Offset: 0}, nil }
	if _, err := module(t, s, fast)(context.Background(), []byte("abc"), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if s.count("Status") != 1 {
		t.Errorf("calls %v", s.calls)
	}
}

func TestResubmissions(t *testing.T) {
	for name, tc := range map[string]struct {
		fail    error
		uploads int
	}{
		"a lost job is submitted again":     {gateway.ErrJobLost, 1},
		"a vanished job is submitted again": {gateway.ErrJobNotFound, 1},
		"a vanished upload is sent again":   {gateway.ErrUploadNotFound, 2},
		"a corrupted upload is sent again":  {gateway.ErrUploadChecksum, 2},
	} {
		t.Run(name, func(t *testing.T) {
			s := &scripted{}
			once := true
			s.submit = func(*toolkitpb.DocumentsSubmitRequest) error {
				if once {
					once = false
					return failure(tc.fail)
				}
				return nil
			}
			if _, err := module(t, s, fast)(context.Background(), []byte("doc"), "application/pdf"); err != nil {
				t.Fatal(err)
			}
			if s.count("Begin") != tc.uploads || s.count("Submit") != 2 {
				t.Errorf("calls %v", s.calls)
			}
		})
	}
	s := &scripted{submit: func(*toolkitpb.DocumentsSubmitRequest) error { return failure(gateway.ErrJobLost) }}
	if _, err := module(t, s, fast)(context.Background(), []byte("doc"), "application/pdf"); !errors.Is(err, gateway.ErrJobLost) {
		t.Errorf("always lost: %v", err)
	}
	if s.count("Submit") != 3 {
		t.Errorf("submitted %d times, want 1 + 2 resubmissions", s.count("Submit"))
	}
}

func TestBusyFailsAtOnce(t *testing.T) {
	s := &scripted{begin: func() (*toolkitpb.BeginResponse, error) {
		return nil, failure(errcode.Wrap(errcode.SettingsProviderBusy, gateway.ErrUploadBudget, "id", ports.KleiaToolkit))
	}}
	_, err := module(t, s, fast)(context.Background(), []byte("doc"), "application/pdf")
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsProviderBusy || s.count("Begin") != 1 {
		t.Errorf("busy: %v, calls %v", err, s.calls)
	}
}

// An upload whose job was never submitted is aborted: the gateway's disk
// budget does not wait for its session to expire.
func TestAnUploadGivenUpBeforeItsSubmitIsAborted(t *testing.T) {
	s := &scripted{submit: func(*toolkitpb.DocumentsSubmitRequest) error {
		return failure(errcode.Wrap(errcode.SettingsProviderBusy, gateway.ErrQueueFull, "id", ports.KleiaToolkit))
	}}
	if _, err := module(t, s, fast)(context.Background(), []byte("doc"), "application/pdf"); err == nil {
		t.Fatal("a busy submit read")
	}
	if s.count("Abort") != 1 {
		t.Errorf("calls %v", s.calls)
	}
	ok := &scripted{}
	if _, err := module(t, ok, fast)(context.Background(), []byte("doc"), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if ok.count("Abort") != 0 {
		t.Errorf("a submitted upload aborted: %v", ok.calls)
	}
}

func TestTheWatchReconnectsFromTheLastCursor(t *testing.T) {
	s := &scripted{}
	var afters []string
	s.watch = func(r *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		afters = append(afters, r.GetAfter())
		if len(afters) == 1 {
			_ = stream.Send(&toolkitpb.WatchResponse{Cursor: "c1", Event: &toolkitpb.WatchResponse_Progress{Progress: &toolkitpb.Progress{}}})
			return status.Error(codes.Unavailable, "restarting")
		}
		return stream.Send(&toolkitpb.WatchResponse{Cursor: "c2", Event: &toolkitpb.WatchResponse_Document{Document: &toolkitpb.ExtractedText{Text: "t"}}})
	}
	if _, err := module(t, s, fast)(context.Background(), []byte("doc"), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if len(afters) != 2 || afters[0] != "" || afters[1] != "c1" {
		t.Errorf("afters %q", afters)
	}
}

func TestAJobFailureIsTheGatewaysError(t *testing.T) {
	s := &scripted{watch: func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		st := wire.ToStatus(errcode.Wrap(errcode.SettingsProviderUnsupported, errors.New("404"),
			"id", ports.KleiaToolkit, "capability", "document_analysis"))
		return stream.Send(&toolkitpb.WatchResponse{Event: &toolkitpb.WatchResponse_Error{Error: st.Proto()}})
	}}
	_, err := module(t, s, fast)(context.Background(), []byte("doc"), "application/pdf")
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsProviderUnsupported || s.count("Watch") != 1 {
		t.Errorf("failure %v, calls %v", err, s.calls)
	}
}

func TestAnOutcomeThatIsNoDocument(t *testing.T) {
	s := &scripted{watch: func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		return stream.Send(&toolkitpb.WatchResponse{})
	}}
	_, err := module(t, s, fast)(context.Background(), []byte("doc"), "application/pdf")
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsProviderUnreachable {
		t.Errorf("no document: %v", err)
	}
	s = &scripted{watch: func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		return stream.Send(&toolkitpb.WatchResponse{Event: &toolkitpb.WatchResponse_Document{Document: &toolkitpb.ExtractedText{Pages: []string{" "}}}})
	}}
	text, err := module(t, s, fast)(context.Background(), []byte("doc"), "application/pdf")
	if !errors.Is(err, ports.ErrDocumentNoText) || len(text.Pages) != 1 {
		t.Errorf("no text: %+v, %v", text, err)
	}
}

func TestTheCapIsATimeoutAndCancelsTheJob(t *testing.T) {
	s := &scripted{watch: func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		<-stream.Context().Done()
		return nil
	}}
	o := fast
	// Long enough for the upload and the submission to land first, even on
	// a loaded machine: the cap is meant to fall during the Watch.
	o.DocumentCap = time.Second
	_, err := module(t, s, o)(context.Background(), []byte("doc"), "application/pdf")
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsProviderTimeout || c.Params["id"] != ports.KleiaToolkit {
		t.Errorf("past the cap: %v", err)
	}
	if s.count("Cancel") != 1 {
		t.Errorf("calls %v", s.calls)
	}
}

func TestAGatewayThatStaysAwayIsUnreachable(t *testing.T) {
	s := &scripted{watch: func(*toolkitpb.WatchRequest, toolkitpb.Jobs_WatchServer) error {
		return status.Error(codes.Unavailable, "down")
	}}
	o := fast
	o.Silence = 30 * time.Millisecond
	_, err := module(t, s, o)(context.Background(), []byte("doc"), "application/pdf")
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsProviderUnreachable {
		t.Errorf("away: %v", err)
	}
}

func TestNothingIsUploadedForARefusedDocument(t *testing.T) {
	s := &scripted{}
	extract := module(t, s, fast)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("META-INF/rights.xml")
	_, _ = w.Write([]byte(`<rights/>`))
	_ = z.Close()
	if _, err := extract(context.Background(), b.Bytes(), ports.EPUBMediaType); !errors.Is(err, ports.ErrDocumentEncrypted) {
		t.Errorf("a protected book: %v", err)
	}
	_, err := extract(context.Background(), make([]byte, 100<<20+1), "application/pdf")
	if c, ok := errcode.As(err); !ok || c.Code != errcode.DocumentAnalysisTooLarge || c.Params["limit"] != "100" {
		t.Errorf("too large: %v", err)
	}
	if len(s.calls) != 0 {
		t.Errorf("calls %v", s.calls)
	}
}
