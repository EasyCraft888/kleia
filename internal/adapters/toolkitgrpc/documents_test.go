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

func (fake *scripted) called(name string) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.calls = append(fake.calls, name)
}

func (fake *scripted) count(name string) int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	count := 0
	for _, call := range fake.calls {
		if call == name {
			count++
		}
	}
	return count
}

func (fake *scripted) Info(context.Context, *toolkitpb.InfoRequest) (*toolkitpb.InfoResponse, error) {
	return &toolkitpb.InfoResponse{ApiRevision: toolkitgrpc.RequiredAPIRevision}, nil
}

func (fake *scripted) Begin(context.Context, *toolkitpb.BeginRequest) (*toolkitpb.BeginResponse, error) {
	fake.called("Begin")
	if fake.begin != nil {
		return fake.begin()
	}
	return &toolkitpb.BeginResponse{UploadId: "u"}, nil
}

func (fake *scripted) Append(_ context.Context, request *toolkitpb.AppendRequest) (*toolkitpb.AppendResponse, error) {
	fake.called("Append")
	if fake.appendf != nil {
		return fake.appendf(request)
	}
	end := request.GetOffset() + uint64(len(request.GetChunk()))
	return &toolkitpb.AppendResponse{Offset: end}, nil
}

func (fake *scripted) Status(context.Context, *toolkitpb.StatusRequest) (*toolkitpb.StatusResponse, error) {
	fake.called("Status")
	return fake.status()
}

func (fake *scripted) Abort(context.Context, *toolkitpb.AbortRequest) (*toolkitpb.AbortResponse, error) {
	fake.called("Abort")
	return &toolkitpb.AbortResponse{}, nil
}

func (fake *scripted) Submit(_ context.Context, request *toolkitpb.DocumentsSubmitRequest) (*toolkitpb.DocumentsSubmitResponse, error) {
	fake.called("Submit")
	if fake.submit != nil {
		if err := fake.submit(request); err != nil {
			return nil, err
		}
	}
	return &toolkitpb.DocumentsSubmitResponse{}, nil
}

func (fake *scripted) Watch(request *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
	fake.called("Watch")
	if fake.watch != nil {
		return fake.watch(request, stream)
	}
	return stream.Send(&toolkitpb.WatchResponse{Cursor: "1", Event: &toolkitpb.WatchResponse_Document{Document: &toolkitpb.ExtractedText{Text: "text"}}})
}

func (fake *scripted) Cancel(context.Context, *toolkitpb.CancelRequest) (*toolkitpb.CancelResponse, error) {
	fake.called("Cancel")
	return &toolkitpb.CancelResponse{}, nil
}

func (fake *scripted) Ack(context.Context, *toolkitpb.AckRequest) (*toolkitpb.AckResponse, error) {
	fake.called("Ack")
	return &toolkitpb.AckResponse{}, nil
}

// fast are job options for tests: millisecond retries.
var fast = toolkitgrpc.JobOptions{ChunkBytes: 4, Silence: 2 * time.Second, Backoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond}

// module is the document module of a client reaching script.
func module(t *testing.T, script *scripted, options toolkitgrpc.JobOptions) func(context.Context, []byte, string) (ports.ExtractedText, error) {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	grpcServer := grpc.NewServer()
	toolkitpb.RegisterToolkitServer(grpcServer, script)
	toolkitpb.RegisterUploadsServer(grpcServer, script)
	toolkitpb.RegisterDocumentsServer(grpcServer, script)
	toolkitpb.RegisterJobsServer(grpcServer, script)
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(grpcServer.Stop)
	client := toolkitgrpc.New(toolkitgrpc.Options{Jobs: options, Dialer: func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }})
	t.Cleanup(func() { _ = client.Close() })
	return client.DocumentModule(ports.ToolkitSettings{}).Extract
}

// failure is err as the gateway sends it.
func failure(err error) error { return wire.ToStatus(err).Err() }

func TestTheModule(t *testing.T) {
	client := toolkitgrpc.New(toolkitgrpc.Options{})
	documentModule := client.DocumentModule(ports.ToolkitSettings{URL: "https://toolkit.example.org"})
	if documentModule.ID != ports.KleiaToolkit || !documentModule.Remote || !documentModule.Supports(ports.DocumentEbook) || !documentModule.Supports(ports.DocumentImage) || documentModule.Supports(ports.DocumentOther) {
		t.Errorf("module %+v", documentModule)
	}
}

func TestAnUploadResumesAfterATransportFailure(t *testing.T) {
	script := &scripted{}
	lost := 0
	script.appendf = func(request *toolkitpb.AppendRequest) (*toolkitpb.AppendResponse, error) {
		if request.GetOffset() == 4 && lost < 2 {
			lost++
			return nil, status.Error(codes.Unavailable, "gone")
		}
		return &toolkitpb.AppendResponse{Offset: request.GetOffset() + uint64(len(request.GetChunk()))}, nil
	}
	statuses := 0
	script.status = func() (*toolkitpb.StatusResponse, error) {
		statuses++
		if statuses == 1 {
			return nil, status.Error(codes.Unavailable, "still gone")
		}
		return &toolkitpb.StatusResponse{Offset: 4}, nil
	}
	text, err := module(t, script, fast)(context.Background(), []byte("0123456789"), "application/pdf")
	if err != nil || text.Text != "text" {
		t.Fatalf("read %+v, %v", text, err)
	}
	if script.count("Ack") != 1 || script.count("Status") != 2 {
		t.Errorf("calls %v", script.calls)
	}
}

func TestAnOffsetPastTheConfirmedOneAsksTheStatus(t *testing.T) {
	script := &scripted{}
	first := true
	script.appendf = func(request *toolkitpb.AppendRequest) (*toolkitpb.AppendResponse, error) {
		if first {
			first = false
			return nil, failure(gateway.ErrUploadOffset)
		}
		return &toolkitpb.AppendResponse{Offset: request.GetOffset() + uint64(len(request.GetChunk()))}, nil
	}
	script.status = func() (*toolkitpb.StatusResponse, error) { return &toolkitpb.StatusResponse{Offset: 0}, nil }
	if _, err := module(t, script, fast)(context.Background(), []byte("abc"), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if script.count("Status") != 1 {
		t.Errorf("calls %v", script.calls)
	}
}

func TestResubmissions(t *testing.T) {
	for name, testCase := range map[string]struct {
		fail    error
		uploads int
	}{
		"a lost job is submitted again":     {gateway.ErrJobLost, 1},
		"a vanished job is submitted again": {gateway.ErrJobNotFound, 1},
		"a vanished upload is sent again":   {gateway.ErrUploadNotFound, 2},
		"a corrupted upload is sent again":  {gateway.ErrUploadChecksum, 2},
	} {
		t.Run(name, func(t *testing.T) {
			script := &scripted{}
			once := true
			script.submit = func(*toolkitpb.DocumentsSubmitRequest) error {
				if once {
					once = false
					return failure(testCase.fail)
				}
				return nil
			}
			if _, err := module(t, script, fast)(context.Background(), []byte("doc"), "application/pdf"); err != nil {
				t.Fatal(err)
			}
			if script.count("Begin") != testCase.uploads || script.count("Submit") != 2 {
				t.Errorf("calls %v", script.calls)
			}
		})
	}
	script := &scripted{submit: func(*toolkitpb.DocumentsSubmitRequest) error { return failure(gateway.ErrJobLost) }}
	if _, err := module(t, script, fast)(context.Background(), []byte("doc"), "application/pdf"); !errors.Is(err, gateway.ErrJobLost) {
		t.Errorf("always lost: %v", err)
	}
	if script.count("Submit") != 3 {
		t.Errorf("submitted %d times, want 1 + 2 resubmissions", script.count("Submit"))
	}
}

func TestBusyFailsAtOnce(t *testing.T) {
	script := &scripted{begin: func() (*toolkitpb.BeginResponse, error) {
		return nil, failure(errcode.Wrap(errcode.SettingsProviderBusy, gateway.ErrUploadBudget, "id", ports.KleiaToolkit))
	}}
	_, err := module(t, script, fast)(context.Background(), []byte("doc"), "application/pdf")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderBusy || script.count("Begin") != 1 {
		t.Errorf("busy: %v, calls %v", err, script.calls)
	}
}

// An upload whose job was never submitted is aborted: the gateway's disk
// budget does not wait for its session to expire.
func TestAnUploadGivenUpBeforeItsSubmitIsAborted(t *testing.T) {
	script := &scripted{submit: func(*toolkitpb.DocumentsSubmitRequest) error {
		return failure(errcode.Wrap(errcode.SettingsProviderBusy, gateway.ErrQueueFull, "id", ports.KleiaToolkit))
	}}
	if _, err := module(t, script, fast)(context.Background(), []byte("doc"), "application/pdf"); err == nil {
		t.Fatal("a busy submit read")
	}
	if script.count("Abort") != 1 {
		t.Errorf("calls %v", script.calls)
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
	script := &scripted{}
	var afters []string
	script.watch = func(request *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		afters = append(afters, request.GetAfter())
		if len(afters) == 1 {
			_ = stream.Send(&toolkitpb.WatchResponse{Cursor: "c1", Event: &toolkitpb.WatchResponse_Progress{Progress: &toolkitpb.Progress{}}})
			return status.Error(codes.Unavailable, "restarting")
		}
		return stream.Send(&toolkitpb.WatchResponse{Cursor: "c2", Event: &toolkitpb.WatchResponse_Document{Document: &toolkitpb.ExtractedText{Text: "t"}}})
	}
	if _, err := module(t, script, fast)(context.Background(), []byte("doc"), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if len(afters) != 2 || afters[0] != "" || afters[1] != "c1" {
		t.Errorf("afters %q", afters)
	}
}

func TestAJobFailureIsTheGatewaysError(t *testing.T) {
	script := &scripted{watch: func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		grpcStatus := wire.ToStatus(errcode.Wrap(errcode.SettingsProviderUnsupported, errors.New("404"),
			"id", ports.KleiaToolkit, "capability", "document_analysis"))
		return stream.Send(&toolkitpb.WatchResponse{Event: &toolkitpb.WatchResponse_Error{Error: grpcStatus.Proto()}})
	}}
	_, err := module(t, script, fast)(context.Background(), []byte("doc"), "application/pdf")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnsupported || script.count("Watch") != 1 {
		t.Errorf("failure %v, calls %v", err, script.calls)
	}
}

func TestAnOutcomeThatIsNoDocument(t *testing.T) {
	script := &scripted{watch: func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		return stream.Send(&toolkitpb.WatchResponse{})
	}}
	_, err := module(t, script, fast)(context.Background(), []byte("doc"), "application/pdf")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnreachable {
		t.Errorf("no document: %v", err)
	}
	script = &scripted{watch: func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		return stream.Send(&toolkitpb.WatchResponse{Event: &toolkitpb.WatchResponse_Document{Document: &toolkitpb.ExtractedText{Pages: []string{" "}}}})
	}}
	text, err := module(t, script, fast)(context.Background(), []byte("doc"), "application/pdf")
	if !errors.Is(err, ports.ErrDocumentNoText) || len(text.Pages) != 1 {
		t.Errorf("no text: %+v, %v", text, err)
	}
}

func TestTheCapIsATimeoutAndCancelsTheJob(t *testing.T) {
	script := &scripted{watch: func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		<-stream.Context().Done()
		return nil
	}}
	options := fast
	// Long enough for the upload and the submission to land first, even on
	// a loaded machine: the cap is meant to fall during the Watch.
	options.DocumentCap = time.Second
	_, err := module(t, script, options)(context.Background(), []byte("doc"), "application/pdf")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderTimeout || coded.Params["id"] != ports.KleiaToolkit {
		t.Errorf("past the cap: %v", err)
	}
	if script.count("Cancel") != 1 {
		t.Errorf("calls %v", script.calls)
	}
}

func TestAGatewayThatStaysAwayIsUnreachable(t *testing.T) {
	script := &scripted{watch: func(*toolkitpb.WatchRequest, toolkitpb.Jobs_WatchServer) error {
		return status.Error(codes.Unavailable, "down")
	}}
	options := fast
	options.Silence = 30 * time.Millisecond
	_, err := module(t, script, options)(context.Background(), []byte("doc"), "application/pdf")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnreachable {
		t.Errorf("away: %v", err)
	}
}

func TestNothingIsUploadedForARefusedDocument(t *testing.T) {
	script := &scripted{}
	extract := module(t, script, fast)
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	entry, _ := archive.Create("META-INF/rights.xml")
	_, _ = entry.Write([]byte(`<rights/>`))
	_ = archive.Close()
	if _, err := extract(context.Background(), buffer.Bytes(), ports.EPUBMediaType); !errors.Is(err, ports.ErrDocumentEncrypted) {
		t.Errorf("a protected book: %v", err)
	}
	_, err := extract(context.Background(), make([]byte, 100<<20+1), "application/pdf")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.DocumentAnalysisTooLarge || coded.Params["limit"] != "100" {
		t.Errorf("too large: %v", err)
	}
	if len(script.calls) != 0 {
		t.Errorf("calls %v", script.calls)
	}
}
