package acceptance_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/attachmentfs"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/attachment/imageprep"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Send steps (E17-2): the interface's ChatService (registration by path and
// by bytes, Send, Open) and its asset handler, on the real session manager,
// agent loop, attachment Keeper, file-system attachment store and SQLite
// database, in a temporary application folder, as cmd/assistant wires them.
// The model is the scripted llmtest double; a tool goes through the real
// security core with the commandtest doubles.

const (
	sendConv = ports.ConversationID("c1")
	sendNew  = ports.ConversationID("c2")
)

type sendWorld struct {
	root   string
	disk   string // the user's files
	dirs   appdirs.Dirs
	limits ports.AttachmentLimits

	db      *sqlite.Store
	blobs   *attachmentfs.Store
	keeper  *attachment.Keeper
	llm     *llmtest.LLM
	tools   *registry.Registry
	manager *session.Manager
	chat    *wails.ChatService

	approver *commandtest.Approver
	handler  *commandtest.Handler
	scripted bool // the model's answer is set by the scenario

	mu      sync.Mutex
	events  []agent.Event
	changed chan ports.ConversationID

	contents   map[string][]byte               // by file name
	registered map[string]wails.AttachmentInfo // by file name
	infos      []wails.AttachmentInfo
	results    []wails.AttachResult
	regErr     error
	sendErr    error
	opened     wails.ChatState
	answer     *httptest.ResponseRecorder
	strays     map[string]string // unreferenced blob id, by age

	picker  scriptedPicker // the native file dialog (E17-4)
	picking []wails.Picking

	drops   scriptedDrops // the native file drop (E17-5)
	dropped []wails.Dropped

	// Open and Save as (E17-7).
	opener    recordingOpener
	saver     scriptedSaveDialog
	temp      string // the system's temporary folder
	copies    *wails.AttachmentCopies
	target    string // the id an action is on
	actionErr error
	stale     string // copies folder of an earlier session

	// Images (E17-8).
	provider  ports.LLM        // a real adapter serving the model; nil: llm
	transport *replayTransport // the provider's replaying transport
	converted []byte           // what the HEIC converter returns

	// Text files (E17-9).
	local     *llmtest.LLM // the local model; nil: none configured
	usage     *textUsage   // the usage of the model calls; nil: not recorded
	summaries []wails.SummaryProgress
	estimate  wails.SummaryEstimate
	estErr    error
	// lastSummary is the summary the local model answers last.
	lastSummary string
	// onRun is what the user does once a summary runs; nil: cancel it.
	onRun func() error

	// PDF documents (E17-10): the extractor of their text.
	extractor ports.TextExtractor

	// Audio and video (E17-13): the transcription settings, what the steps of
	// a later ticket add to the wiring, and the events they listen to.
	transcription ports.TranscriptionSettings
	wire          []func(*session.Deps)
	options       []wails.ChatOption
	listen        []func(name string, data any)
}

// laterSendSteps are the steps, on the send world, of a ticket whose steps
// file stays out of the build (a build tag) until its production code
// lands: the file adds them here from its init.
var laterSendSteps []func(sc *godog.ScenarioContext, world func() *sendWorld)

func newSendWorld(ctx context.Context) (*sendWorld, error) {
	tmp, err := os.MkdirTemp("", "kleia-send-")
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return nil, err
	}
	w := &sendWorld{
		root: root, disk: filepath.Join(root, "disk"), dirs: appdirs.In(filepath.Join(root, appdirs.Name)), temp: filepath.Join(root, "tmp"),
		llm:      llmtest.New(),
		contents: map[string][]byte{}, registered: map[string]wails.AttachmentInfo{}, strays: map[string]string{},
		changed: make(chan ports.ConversationID, 16), extractor: fakeExtractor{},
	}
	for _, dir := range []string{w.disk, w.temp} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	w.copies = wails.NewAttachmentCopies(w.temp)
	if err := w.start(ctx); err != nil {
		return nil, err
	}
	return w, w.createConversation(ctx, sendConv)
}

// start opens the database and wires the services, as at application
// start: registrations of a previous run are gone.
func (w *sendWorld) start(ctx context.Context) error {
	if err := os.MkdirAll(w.dirs.Data, 0o700); err != nil {
		return err
	}
	db, err := openStore(ctx, w.dirs.Database)
	if err != nil {
		return err
	}
	w.db, w.blobs = db, attachmentfs.New(w.dirs.Attachments)
	w.keeper = attachment.NewKeeper(db, w.blobs, func() ports.AttachmentLimits { return w.limits }, attachment.WithOnDelete(w.copies.Forget),
		attachment.WithTextExtractor(w.extractor))
	w.manager = nil
	return nil
}

// services builds the session manager and the chat service, once the
// scenario has set the tools.
func (w *sendWorld) services() error {
	if w.manager != nil {
		return nil
	}
	deps := session.Deps{
		Store: w.db, Models: w.models(), Attachments: w.keeper, Blobs: w.blobs,
		Summaries: w.keeper, Limits: func() ports.AttachmentLimits { return w.limits }, Extractor: w.extractor,
		Sink: func(_ ports.ConversationID, e agent.Event) {
			w.mu.Lock()
			w.events = append(w.events, e)
			w.mu.Unlock()
		},
		Changed: func(id ports.ConversationID) { w.changed <- id },
	}
	if w.tools != nil {
		deps.Tools = w.tools
	}
	if w.usage != nil {
		deps.Usage = w.usage
	}
	for _, wire := range w.wire {
		wire(&deps)
	}
	m, err := session.New(deps)
	if err != nil {
		return err
	}
	w.manager = m
	settings := func() ports.Settings { return ports.Settings{Attachments: w.limits, Transcription: w.transcription} }
	options := append([]wails.ChatOption{
		wails.WithFilePicker(&w.picker, w.emitted), wails.WithFileDrops(&w.drops, w.emitted), wails.WithBlobs(w.blobs),
		wails.WithOpener(&w.opener, w.copies), wails.WithSaveDialog(&w.saver), wails.WithTextExtractor(w.extractor),
	}, w.options...)
	w.chat = wails.NewChatService(m, w.db, w.keeper, w.dirs.Protected(), settings, options...)
	return nil
}

func (w *sendWorld) close() {
	if w.db != nil {
		_ = w.db.Close()
	}
	_ = os.RemoveAll(w.root)
}

func (w *sendWorld) restart(ctx context.Context) error {
	if err := w.db.Close(); err != nil {
		return err
	}
	return w.start(ctx)
}

func (w *sendWorld) createConversation(ctx context.Context, id ports.ConversationID) error {
	now := time.Now()
	return w.db.Save(ctx, ports.Conversation{ID: id, CreatedAt: now, UpdatedAt: now})
}

func (w *sendWorld) writeFile(name, desc string) error {
	data, err := attachContent(desc)
	if err != nil {
		return err
	}
	w.contents[name] = data
	return os.WriteFile(filepath.Join(w.disk, name), data, 0o600)
}

func (w *sendWorld) registerPaths(ctx context.Context, names ...string) error {
	if err := w.services(); err != nil {
		return err
	}
	// The paths come from Kleia's side, the native dialog here: the
	// interface never hands paths in.
	w.picker.paths = make([]string, len(names))
	for i, n := range names {
		w.picker.paths[i] = filepath.Join(w.disk, n)
	}
	results, err := w.chat.PickFiles(ctx, "register", nil)
	w.keep(results, err)
	return nil
}

// keep records the attachments registered by a call, and its first
// refusal.
func (w *sendWorld) keep(results []wails.AttachResult, err error) {
	w.results, w.infos, w.regErr = results, nil, err
	for _, r := range results {
		switch {
		case r.Attachment != nil:
			w.infos = append(w.infos, *r.Attachment)
			w.registered[r.Name] = *r.Attachment
		case w.regErr == nil && r.Error != nil:
			w.regErr = errcode.New(r.Error.Code, flattenParams(r.Error.Params)...)
		}
	}
}

func flattenParams(params map[string]string) []string {
	out := make([]string, 0, 2*len(params))
	for k, v := range params {
		out = append(out, k, v)
	}
	return out
}

// register puts the files on the user's disk, then registers them by path:
// a registration that fails here breaks the scenario.
func (w *sendWorld) register(ctx context.Context, pairs ...string) error {
	var names []string
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i] == "" {
			continue
		}
		if err := w.writeFile(pairs[i], pairs[i+1]); err != nil {
			return err
		}
		names = append(names, pairs[i])
	}
	if err := w.registerPaths(ctx, names...); err != nil {
		return err
	}
	return w.regErr
}

func (w *sendWorld) ids(names ...string) ([]string, error) {
	ids := make([]string, 0, len(names))
	for _, n := range names {
		if n == "" {
			continue
		}
		info, ok := w.registered[n]
		if !ok {
			return nil, fmt.Errorf("%s is not registered", n)
		}
		ids = append(ids, info.ID)
	}
	return ids, nil
}

// send sends through the interface's ChatService and waits for the saved
// conversation; sendErr is the refusal at once, or the outcome of the run.
func (w *sendWorld) send(ctx context.Context, conv ports.ConversationID, text string, ids []wails.AttachmentRef) error {
	if err := w.services(); err != nil {
		return err
	}
	if !w.scripted {
		w.llm.Push(llmtest.Text("Done."))
	}
	w.scripted = false
	if w.sendErr = w.chat.Send(ctx, string(conv), text, "", ids); w.sendErr != nil {
		return nil
	}
	deadline := time.After(10 * time.Second)
	select {
	case <-w.changed:
	// Preparing a large image is slow under the race detector.
	case <-deadline:
		return errors.New("the request did not end")
	}
	// Changed comes just before the request is released: wait for it, or the
	// next message is refused as agent.busy.
	for w.manager.Running(conv) {
		select {
		case <-deadline:
			return errors.New("the request was not released")
		case <-time.After(time.Millisecond):
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, e := range w.events {
		if f, ok := e.(agent.Finished); ok {
			w.sendErr = f.Err
		}
	}
	return nil
}

func (w *sendWorld) sendNames(ctx context.Context, conv ports.ConversationID, text string, names ...string) error {
	ids, err := w.ids(names...)
	if err != nil {
		return err
	}
	refs := make([]wails.AttachmentRef, 0, len(ids))
	for _, n := range names {
		if n != "" {
			refs = append(refs, wails.AttachmentRef{ID: w.registered[n].ID, Name: n})
		}
	}
	return w.send(ctx, conv, text, refs)
}

func (w *sendWorld) blobPath(id string) string { return filepath.Join(w.dirs.Attachments, id[:2], id) }

func (w *sendWorld) stored(ctx context.Context, id string) (bool, error) {
	_, err := w.blobs.Get(ctx, id)
	if errors.Is(err, ports.ErrAttachmentNotFound) {
		return false, nil
	}
	return err == nil, err
}

// lastUserParts are the parts of the last user message of the last request.
func (w *sendWorld) lastUserParts() ([]ports.Part, error) {
	req, ok := w.llm.LastRequest()
	if !ok {
		return nil, fmt.Errorf("the model received no request (%w)", w.sendErr)
	}
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == ports.RoleUser {
			return req.Messages[i].Parts, nil
		}
	}
	return nil, errors.New("no user message in the request")
}

var quotedName = regexp.MustCompile(`"([^"]+)"`)

// expectParts checks the parts the model received: the text if any, then
// the images of the named files, in order, each after its label (E17-8)
// and prepared for the model.
func (w *sendWorld) expectParts(text, images string) error {
	got, err := w.lastUserParts()
	if err != nil {
		return err
	}
	var want []ports.Part
	if text != "" {
		want = append(want, ports.TextPart{Text: text})
	}
	for _, m := range quotedName.FindAllStringSubmatch(images, -1) {
		img, err := imageprep.Prepare(w.contents[m[1]], w.imageLimits())
		if err != nil {
			return err
		}
		want = append(want, ports.TextPart{Text: agent.Label(m[1])}, ports.ImagePart{MediaType: img.MediaType, Data: img.Data})
	}
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		return fmt.Errorf("the model received %q, want %q", got, want)
	}
	return nil
}

func (w *sendWorld) request(target string) {
	w.answer = httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
	wails.AttachmentHandler(w.blobs).ServeHTTP(w.answer, req)
}

func (w *sendWorld) stray(ctx context.Context, age string) error {
	d, ok := map[string]time.Duration{"2 hours ago": 2 * time.Hour, "1 minute ago": time.Minute}[age]
	if !ok {
		return fmt.Errorf("unknown age %q", age)
	}
	id, err := w.blobs.Put(ctx, []byte("stray blob "+age))
	if err != nil {
		return err
	}
	at := time.Now().Add(-d)
	w.strays[age] = id
	return os.Chtimes(w.blobPath(id), at, at)
}

func (w *sendWorld) table(table *godog.Table) error {
	if w.regErr != nil {
		return w.regErr
	}
	rows := table.Rows[1:]
	if len(w.infos) != len(rows) {
		return fmt.Errorf("received %+v", w.infos)
	}
	for i, row := range rows {
		got := w.infos[i]
		if got.Name != row.Cells[0].Value || got.Kind != row.Cells[1].Value || got.MediaType != row.Cells[2].Value {
			return fmt.Errorf("attachment %d: %+v, want %v", i, got, row.Cells)
		}
	}
	return nil
}

func initSend(sc *godog.ScenarioContext) {
	var w *sendWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w != nil {
			if w.manager != nil {
				w.manager.Cancel(sendConv)
			}
			w.close()
		}
		return ctx, nil
	})

	step(sc, `^Kleia runs in a fresh application folder with a model that reads images$`, func(ctx context.Context) error {
		var err error
		w, err = newSendWorld(ctx)
		return err
	})
	step(sc, `^the model does not read images$`, func() {
		w.llm.WithCapabilities(ports.Capabilities{Tools: true, ContextWindow: 200_000})
	})
	step(sc, `^the attachment settings allow (\d+) MB per file$`, func(mb int) {
		w.limits.MaxFileBytes = int64(mb) << 20
	})

	// Registering.
	step(sc, `^the user's disk holds "([^"]+)" with (.+) and "([^"]+)" with (.+)$`, func(a, da, b, db string) error {
		if err := w.writeFile(a, da); err != nil {
			return err
		}
		return w.writeFile(b, db)
	})
	step(sc, `^the user's disk holds the folder "([^"]+)"$`, func(name string) error {
		return os.Mkdir(filepath.Join(w.disk, name), 0o700)
	})
	step(sc, `^the user's disk holds no file "([^"]+)"$`, func(string) {})
	step(sc, `^the user's disk holds "([^"]+)" with (\d+) MB of text$`, func(name string, mb int) error {
		return os.WriteFile(filepath.Join(w.disk, name), bytes.Repeat([]byte("a"), mb<<20), 0o600)
	})
	step(sc, `^the interface registers the paths? of "([^"]+)"(?: and "([^"]+)")?$`, func(ctx context.Context, a, b string) error {
		if b == "" {
			return w.registerPaths(ctx, a)
		}
		return w.registerPaths(ctx, a, b)
	})
	step(sc, `^the interface registers pasted bytes holding (.+), declared "([^"]+)", without a name$`, func(ctx context.Context, desc, mediaType string) error {
		data, err := attachContent(desc)
		if err != nil {
			return err
		}
		if err := w.services(); err != nil {
			return err
		}
		result, err := w.chat.AttachBytes(ctx, "", mediaType, data, nil)
		w.keep([]wails.AttachResult{result}, err)
		return nil
	})
	step(sc, `^the interface receives, in that order, the attachments:$`, func(table *godog.Table) error {
		return w.table(table)
	})
	step(sc, `^each attachment has the size of its file and the SHA-256 of its bytes as id$`, func() error {
		for _, info := range w.infos {
			data := w.contents[info.Name]
			if info.Size != int64(len(data)) || info.ID != sha(data) {
				return fmt.Errorf("%+v, want size %d and id %s", info, len(data), sha(data))
			}
		}
		return nil
	})
	step(sc, `^the registration is refused with the code "([^"]+)" and the parameters:$`, func(code string, table *godog.Table) error {
		return coded(w.regErr, code, table)
	})
	step(sc, `^no attachment is stored$`, func(ctx context.Context) error {
		blobs, err := w.blobs.List(ctx)
		if err != nil || len(blobs) != 0 {
			return fmt.Errorf("stored %v (%w)", blobs, err)
		}
		return nil
	})
	step(sc, `^the user registered "([^"]+)" holding ([^,]+?)(?: and "([^"]+)" holding ([^,]+))?$`, func(ctx context.Context, a, da, b, db string) error {
		return w.register(ctx, a, da, b, db)
	})
	step(sc, `^the user registered "([^"]+)" holding ([^,]+), for a new conversation$`, func(ctx context.Context, name, desc string) error {
		if err := w.createConversation(ctx, sendNew); err != nil {
			return err
		}
		return w.register(ctx, name, desc)
	})

	// Sending.
	step(sc, `^the user sends "([^"]*)" with "([^"]+)"(?: then "([^"]+)")?$`, func(ctx context.Context, text, a, b string) error {
		return w.sendNames(ctx, sendConv, text, a, b)
	})
	step(sc, `^the user sent "([^"]*)" with "([^"]+)"$`, func(ctx context.Context, text, name string) error {
		if err := w.sendNames(ctx, sendConv, text, name); err != nil {
			return err
		}
		return w.sendErr
	})
	step(sc, `^the user sends "([^"]*)" with "([^"]+)" in the new conversation$`, func(ctx context.Context, text, name string) error {
		return w.sendNames(ctx, sendNew, text, name)
	})
	step(sc, `^the user sends no text with "([^"]+)"$`, func(ctx context.Context, name string) error {
		return w.sendNames(ctx, sendConv, "", name)
	})
	step(sc, `^the user sends no text and no attachment$`, func(ctx context.Context) error {
		return w.send(ctx, sendConv, "", nil)
	})
	step(sc, `^the user sends "([^"]*)" with no attachment$`, func(ctx context.Context, text string) error {
		return w.send(ctx, sendConv, text, nil)
	})
	step(sc, `^the model receives in the earlier message the text "([^"]+)", then "([^"]+)"$`, func(text, placeholder string) error {
		if w.sendErr != nil {
			return w.sendErr
		}
		req, ok := w.llm.LastRequest()
		if !ok {
			return errors.New("the model received no request")
		}
		var got []string
		for _, p := range req.Messages[0].Parts {
			t, ok := p.(ports.TextPart)
			if !ok {
				return fmt.Errorf("a %T in the earlier message", p)
			}
			got = append(got, strings.TrimSpace(t.Text))
		}
		if fmt.Sprint(got) != fmt.Sprint([]string{text, placeholder}) {
			return fmt.Errorf("the earlier message reads %q", got)
		}
		return nil
	})
	step(sc, `^the interface is told with the code "([^"]+)" and the parameters:$`, func(code string, table *godog.Table) error {
		w.mu.Lock()
		defer w.mu.Unlock()
		var notices []agent.Notice
		for _, e := range w.events {
			if n, ok := e.(agent.Notice); ok {
				notices = append(notices, n)
			}
		}
		if len(notices) != 1 || string(notices[0].Code) != code {
			return fmt.Errorf("notices %+v, want one %s", notices, code)
		}
		return sameParams(notices[0].Params, table)
	})
	step(sc, `^the conversation still holds the attachment "([^"]+)"$`, func(ctx context.Context, name string) error {
		c, err := w.db.Load(ctx, sendConv)
		if err != nil {
			return err
		}
		if a, ok := c.Messages[0].Parts[1].(ports.AttachmentPart); !ok || a.Name != name {
			return fmt.Errorf("first message %+v", c.Messages[0].Parts)
		}
		return nil
	})
	step(sc, `^the user sends "([^"]*)" with the attachment id "([^"]+)"$`, func(ctx context.Context, text, id string) error {
		return w.send(ctx, sendConv, text, []wails.AttachmentRef{{ID: id, Name: "photo.png"}})
	})
	step(sc, `^the model receives the text "([^"]+)", then (.+)$`, func(text, images string) error {
		return w.expectParts(text, images)
	})
	step(sc, `^the model receives only (the image of "[^"]+")$`, func(images string) error {
		return w.expectParts("", images)
	})
	step(sc, `^nothing reaches the model$`, func() error {
		if n := len(w.llm.Requests()); n != 0 {
			return fmt.Errorf("the model was called %d times", n)
		}
		return nil
	})
	step(sc, `^the send fails with the code "([^"]+)"$`, func(code string) error {
		if c, ok := errcode.As(w.sendErr); !ok || string(c.Code) != code {
			return fmt.Errorf("error %w, want %s", w.sendErr, code)
		}
		return nil
	})
	step(sc, `^the send fails with the code "([^"]+)" and the parameters:$`, func(code string, table *godog.Table) error {
		return coded(w.sendErr, code, table)
	})
	step(sc, `^the send fails with the code "([^"]+)" and the id of "([^"]+)"$`, func(code, name string) error {
		c, ok := errcode.As(w.sendErr)
		if !ok || string(c.Code) != code || c.Params["id"] != w.registered[name].ID || len(c.Params) != 1 {
			return fmt.Errorf("error %w, want %s with the id of %s", w.sendErr, code, name)
		}
		return nil
	})
	step(sc, `^the saved conversation holds no message$`, func(ctx context.Context) error {
		c, err := w.db.Load(ctx, sendConv)
		if err != nil || len(c.Messages) != 0 {
			return fmt.Errorf("messages %+v (%w)", c.Messages, err)
		}
		return nil
	})
	step(sc, `^the conversation list shows the title "([^"]+)"$`, func(ctx context.Context, title string) error {
		list, err := w.db.List(ctx)
		if err != nil {
			return err
		}
		for _, c := range list {
			if c.ID == sendConv && c.Title == title {
				return nil
			}
		}
		return fmt.Errorf("list %+v", list)
	})
	step(sc, `^searching the conversations for "([^"]+)" finds it$`, func(ctx context.Context, query string) error {
		found, err := w.db.Search(ctx, query)
		if err != nil || len(found) != 1 || found[0].ID != sendConv {
			return fmt.Errorf("found %+v (%w)", found, err)
		}
		return nil
	})

	// Provenance.
	step(sc, `^the side-effect tool "([^"]+)" runs automatically by the user's rules$`, func(name string) error {
		log := &commandtest.Log{}
		w.approver = &commandtest.Approver{Log: log}
		core, err := command.NewCore(command.Deps{
			Policy:   mustPolicy([]ports.PermissionRule{{Pattern: name, Level: ports.LevelAuto}}),
			Approver: w.approver, Journal: &commandtest.Journal{Log: log},
		})
		if err != nil {
			return err
		}
		w.handler = commandtest.NewHandler(name)
		w.handler.Impact = command.SideEffect
		cmd, err := core.Wrap(w.handler)
		if err != nil {
			return err
		}
		w.tools = registry.New()
		return w.tools.Register(cmd)
	})
	step(sc, `^the model answers by calling "([^"]+)"$`, func(name string) {
		w.llm.Push(llmtest.Calls("", llmtest.Call("t1", name, `{}`)), llmtest.Text("Saved."))
		w.scripted = true
	})
	step(sc, `^the message holding "([^"]+)" has the user's origin$`, func(ctx context.Context, name string) error {
		if w.sendErr != nil {
			return w.sendErr
		}
		c, err := w.db.Load(ctx, sendConv)
		if err != nil {
			return err
		}
		for _, m := range c.Messages {
			for _, p := range m.Parts {
				if a, ok := p.(ports.AttachmentPart); ok && a.Name == name {
					if m.Role != ports.RoleUser || m.Origin != ports.OriginUser {
						return fmt.Errorf("message %s/%s", m.Role, m.Origin)
					}
					return nil
				}
			}
		}
		return fmt.Errorf("no message holds %s", name)
	})
	step(sc, `^the conversation is never marked as holding external content$`, func(ctx context.Context) error {
		w.mu.Lock()
		for _, e := range w.events {
			if _, ok := e.(agent.Contaminated); ok {
				w.mu.Unlock()
				return errors.New("the interface was told of external content")
			}
		}
		w.mu.Unlock()
		c, err := w.db.Load(ctx, sendConv)
		if err != nil || c.Contaminated {
			return fmt.Errorf("tainted (%w)", err)
		}
		return nil
	})
	step(sc, `^"([^"]+)" ran without asking the user$`, func(string) error {
		if len(w.handler.Calls()) != 1 || len(w.approver.Requests()) != 0 {
			return fmt.Errorf("ran %d times, asked %d times", len(w.handler.Calls()), len(w.approver.Requests()))
		}
		return nil
	})

	// Reopening.
	step(sc, `^Kleia restarts and the interface opens the conversation$`, func(ctx context.Context) error {
		if err := w.restart(ctx); err != nil {
			return err
		}
		if err := w.services(); err != nil {
			return err
		}
		var err error
		w.opened, err = w.chat.Open(ctx, string(sendConv))
		return err
	})
	step(sc, `^the user's turn "([^"]*)" shows the attachment "([^"]+)" of kind "([^"]+)", media type "([^"]+)", with its size and id$`,
		func(text, name, kind, mediaType string) error {
			data := w.contents[name]
			want := wails.AttachmentInfo{ID: sha(data), Name: name, MediaType: mediaType, Size: int64(len(data)), Kind: kind, Available: true}
			for _, m := range w.opened.Messages {
				if m.Role == "user" && m.Text == text && len(m.Attachments) == 1 && reflect.DeepEqual(m.Attachments[0], want) {
					return nil
				}
			}
			return fmt.Errorf("opened %+v, want %+v", w.opened.Messages, want)
		})
	step(sc, `^the interface shows the conversation as not tainted$`, func() error {
		if w.opened.Tainted {
			return errors.New("tainted")
		}
		return nil
	})

	// The asset handler.
	step(sc, `^the WebView requests the attachment "([^"]+)" by its id$`, func(name string) {
		w.request(wails.AttachmentRoute + w.registered[name].ID + "?name=" + name)
	})
	step(sc, `^the WebView requests (an attachment id that is not stored|a path out of the attachments folder|the path of the blob of "([^"]+)" on disk)$`,
		func(what, name string) {
			switch {
			case name != "":
				w.request(wails.AttachmentRoute + w.blobPath(w.registered[name].ID))
			case strings.HasPrefix(what, "an attachment id"):
				w.request(wails.AttachmentRoute + strings.Repeat("0", 64))
			default:
				w.request(wails.AttachmentRoute + "../../config.yaml")
			}
		})
	step(sc, `^the asset handler answers the bytes of (.+) as "([^"]+)"$`, func(desc, mediaType string) error {
		data, err := attachContent(desc)
		if err != nil {
			return err
		}
		if w.answer.Code != http.StatusOK || !bytes.Equal(w.answer.Body.Bytes(), data) || w.answer.Header().Get("Content-Type") != mediaType {
			return fmt.Errorf("answer %d %v %q", w.answer.Code, w.answer.Header(), w.answer.Body.String())
		}
		return nil
	})
	step(sc, `^the answer is inline, named "([^"]+)", and never sniffed$`, func(name string) error {
		h := w.answer.Header()
		if h.Get("Content-Disposition") != "inline; filename*=UTF-8''"+name || h.Get("X-Content-Type-Options") != "nosniff" {
			return fmt.Errorf("headers %v", h)
		}
		return nil
	})
	step(sc, `^the answer forbids scripts and network requests$`, func() error {
		csp := w.answer.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "sandbox") {
			return fmt.Errorf("CSP %q", csp)
		}
		return nil
	})
	step(sc, `^the asset handler answers "not found"$`, func() error {
		if w.answer.Code != http.StatusNotFound {
			return fmt.Errorf("answer %d %q", w.answer.Code, w.answer.Body.String())
		}
		return nil
	})

	// The life of the blobs.
	step(sc, `^the app quits$`, func(ctx context.Context) error {
		if err := w.keeper.Discard(ctx); err != nil {
			return err
		}
		return w.copies.Remove()
	})
	step(sc, `^the attachments folder holds an unreferenced blob stored (.+ ago)$`, func(ctx context.Context, age string) error {
		return w.stray(ctx, age)
	})
	step(sc, `^Kleia starts again$`, func(ctx context.Context) error {
		// A new session, as cmd/assistant starts one.
		w.copies = wails.NewAttachmentCopies(w.temp)
		if err := w.copies.Sweep(); err != nil {
			return err
		}
		if err := w.restart(ctx); err != nil {
			return err
		}
		return w.keeper.Sweep(ctx, time.Now(), attachment.SweepGrace)
	})
	step(sc, `^the (?:blob of "([^"]+)"|unreferenced blob stored (.+ ago)) is (gone|still stored)$`, func(ctx context.Context, name, age, state string) error {
		id := w.strays[age]
		if name != "" {
			id = w.registered[name].ID
		}
		if id == "" {
			return fmt.Errorf("no blob for %q%q", name, age)
		}
		ok, err := w.stored(ctx, id)
		if err != nil {
			return err
		}
		if ok != (state == "still stored") {
			return fmt.Errorf("stored: %v", ok)
		}
		return nil
	})
	step(sc, `^the first conversation is deleted with its attachments$`, func(ctx context.Context) error {
		return w.keeper.DeleteConversation(ctx, sendConv)
	})
	step(sc, `^the blob of "([^"]+)" is removed from the store$`, func(ctx context.Context, name string) error {
		return w.blobs.Delete(ctx, w.registered[name].ID)
	})
	pickSteps(sc, func() *sendWorld { return w })
	dropSteps(sc, func() *sendWorld { return w })
	pasteSteps(sc, func() *sendWorld { return w })
	imageSteps(sc, func() *sendWorld { return w })
	threadSteps(sc, func() *sendWorld { return w })
	textSteps(sc, func() *sendWorld { return w })
	pdfSteps(sc, func() *sendWorld { return w })
	officeSteps(sc, func() *sendWorld { return w })
	budgetSteps(sc, func() *sendWorld { return w })
	for _, steps := range laterSendSteps {
		steps(sc, func() *sendWorld { return w })
	}
}
