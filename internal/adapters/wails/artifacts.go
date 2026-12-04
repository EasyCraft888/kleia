package wails

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// ArtifactViewRoute is the path under which Kleia's asset handler serves
// the page of an artifact to its viewer, by token: /artifact-view/<token>.
// It is served in-process, as the frontend assets are (ADR 0088).
const ArtifactViewRoute = "/artifact-view/"

// ArtifactViewPolicy is the Content-Security-Policy of a served page: the
// barrier of the viewer (ADR 0088). The page runs its own script and style,
// and loads nothing: no request, no frame, no form. Imposed by the header,
// a page can only add restrictions to it.
const ArtifactViewPolicy = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' blob: data:; " +
	"style-src 'unsafe-inline' data:; img-src data: blob:; font-src data:; media-src data: blob:; connect-src 'none'; " +
	"frame-src 'none'; form-action 'none'; base-uri 'none'"

// ArtifactChangedEvent carries the path (a string) of an artifact's file each
// time artifact.update rewrites it: the card re-reads its status and an
// open viewer loads the page again (ADR 0088, "Changing an artifact").
const ArtifactChangedEvent = "artifacts:changed"

// FileManager shows a file in the system's file manager.
type FileManager interface {
	OpenFileManager(path string, selectFile bool) error
}

// SettingsUpdater reads the user's settings and changes them under the
// lock of every save of the settings (UpdateSettings): a change of the
// viewer and one of the settings window are never lost to each other.
type SettingsUpdater interface {
	Current() ports.Settings
	Update(change func(*ports.Settings) error) error
}

// ArtifactDeps are the dependencies of ArtifactService.
type ArtifactDeps struct {
	// Settings returns the current settings: the allowed folders and the
	// artifacts folder are read on each call.
	Settings func() ports.Settings
	// Protected are the zones of the application, never accessible.
	Protected []string
	// Opener opens a file in its default application; nil: Open fails.
	Opener FileOpener
	// Files shows a file in its folder; nil: ShowInFolder fails.
	Files FileManager
	// Records are the artifacts' records: the origin of a page the viewer
	// opens; nil: every page is of unknown origin.
	Records ports.ArtifactStore
	// SettingsStore holds the user's settings, the viewer's "don't ask
	// again" and its revoke change (ADR 0088, F7-12); nil: nothing can be
	// saved.
	SettingsStore SettingsUpdater
	// Policy is the policy the core resolves a call of a conversation
	// under (command.Core.PolicyFor): the user's rules within the
	// conversation's. A page's requests are decided on it, for the page's
	// conversation; nil: no rule allows a domain, every one asks, and
	// "don't ask again" is never offered.
	Policy func(ctx context.Context, conversation ports.ConversationID) (*policy.Policy, error)
	// Fetch runs a page's request: artifact.fetch wrapped by the security
	// core; nil: every request is artifact.fetch_unavailable.
	Fetch ArtifactFetcher
}

// ArtifactService is the card of an artifact in the thread (ADR 0088): the
// status of its file, the actions open and show in folder, and the token
// of its viewer. Direct actions of the user, through the files tools'
// folder rules; nothing is sent to the model.
type ArtifactService struct {
	deps ArtifactDeps
	mu   sync.Mutex
	// tokens are the viewer's tokens, by token and by path; they live while
	// the application runs.
	tokens map[string]string
	paths  map[string]string
	// sessions are the viewer's openings of a page, by id, the oldest
	// first in opened (a page's brokered request, ADR 0088).
	sessions map[string]*pageSession
	opened   []string
}

// NewArtifactService creates the service.
func NewArtifactService(deps ArtifactDeps) *ArtifactService {
	return &ArtifactService{deps: deps, tokens: map[string]string{}, paths: map[string]string{}, sessions: map[string]*pageSession{}}
}

// ArtifactStatus is whether the file of a card is still there, and its size.
type ArtifactStatus struct {
	Exists bool  `json:"exists"`
	Size   int64 `json:"size"`
}

// Status tells whether the file of a card is there: a regular file, inside
// the allowed folders. Anything else is a file no longer there.
func (service *ArtifactService) Status(path string) ArtifactStatus {
	resolved, err := service.check(path)
	if err != nil {
		return ArtifactStatus{}
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return ArtifactStatus{}
	}
	return ArtifactStatus{Exists: true, Size: info.Size()}
}

// Open opens the file of a card in its default application. Only an
// artifact's kind is opened, never a program: another name is
// artifact.unsupported_kind; a path outside the allowed folders or gone
// is the files tools' code.
func (service *ArtifactService) Open(path string) error {
	if service.deps.Opener == nil {
		return fail(errors.New("artifacts: no file opener"))
	}
	resolved, err := service.file(path)
	if err != nil {
		return fail(err)
	}
	if err := service.deps.Opener.OpenFile(resolved); err != nil {
		return fail(fmt.Errorf("artifacts: open %s: %w", resolved, err))
	}
	return nil
}

// ShowInFolder shows the file of a card in the system's file manager.
func (service *ArtifactService) ShowInFolder(path string) error {
	if service.deps.Files == nil {
		return fail(errors.New("artifacts: no file manager"))
	}
	resolved, err := service.file(path)
	if err != nil {
		return fail(err)
	}
	if err := service.deps.Files.OpenFileManager(resolved, true); err != nil {
		return fail(fmt.Errorf("artifacts: show %s: %w", resolved, err))
	}
	return nil
}

// ViewToken returns the token the viewer asks the page with, at
// ArtifactViewRoute: the path must be a page (.html, .htm) inside the
// allowed folders, and exist. The same path keeps its token.
func (service *ArtifactService) ViewToken(path string) (string, error) {
	resolved, err := service.file(path)
	if err != nil {
		return "", fail(err)
	}
	if kind, _ := artifact.KindOf(resolved); kind != ports.ArtifactPage {
		return "", fail(errcode.New(errcode.ArtifactUnsupportedKind, "name", baseName(resolved)))
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if token, ok := service.paths[resolved]; ok {
		return token, nil
	}
	token, err := randomToken()
	if err != nil {
		return "", fail(err)
	}
	service.tokens[token] = resolved
	service.paths[resolved] = token
	return token, nil
}

// randomToken is an unguessable token: a view token, a session id.
func randomToken() (string, error) {
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", fmt.Errorf("artifacts: token: %w", err)
	}
	return hex.EncodeToString(random[:]), nil
}

// pathOf is the path of a token; false for an unknown one.
func (service *ArtifactService) pathOf(token string) (string, bool) {
	service.mu.Lock()
	defer service.mu.Unlock()
	path, ok := service.tokens[token]
	return path, ok
}

// check resolves a path through the files tools' guard, for reading.
func (service *ArtifactService) check(path string) (string, error) {
	guard, err := files.Deps{Settings: service.deps.Settings, Protected: service.deps.Protected}.Guard()
	if err != nil {
		return "", fmt.Errorf("artifacts: %w", err)
	}
	resolved, err := files.CheckAccess(guard, path, fsguard.Read)
	if err != nil {
		return "", fmt.Errorf("artifacts: %w", err)
	}
	return resolved, nil
}

// file resolves the path of an existing file of an artifact's kind: the
// files tools' codes for a refused or missing path, unsupported_kind for
// another name.
func (service *ArtifactService) file(path string) (string, error) {
	resolved, err := service.check(path)
	if err != nil {
		return "", previewError(err)
	}
	if _, ok := artifact.KindOf(resolved); !ok {
		return "", fmt.Errorf("artifacts: %w", errcode.New(errcode.ArtifactUnsupportedKind, "name", baseName(resolved)))
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", previewError(fmt.Errorf("artifacts: %w", err))
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("artifacts: %s: %w", resolved, errcode.New(errcode.FilesNotFound))
	}
	return resolved, nil
}

func baseName(path string) string {
	return path[strings.LastIndexAny(path, `/\`)+1:]
}

// ArtifactViewHandler serves GET and HEAD ArtifactViewRoute<token>: the
// page of the token, read from disk at each request (a reload shows the
// file as it is now), under ArtifactViewPolicy, never sniffed nor cached.
// An unknown token, or a file gone or no longer inside the allowed
// folders, is not found.
func ArtifactViewHandler(service *ArtifactService) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet && request.Method != http.MethodHead {
			writer.Header().Set("Allow", "GET, HEAD")
			http.Error(writer, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		token, ok := strings.CutPrefix(request.URL.Path, ArtifactViewRoute)
		path, known := service.pathOf(token)
		if !ok || !known {
			http.NotFound(writer, request)
			return
		}
		data, err := service.read(path)
		if errors.Is(err, fs.ErrNotExist) {
			http.NotFound(writer, request)
			return
		}
		if err != nil {
			slog.Error("artifact view", "err", err)
			http.NotFound(writer, request)
			return
		}
		header := writer.Header()
		header.Set("Content-Type", "text/html; charset=utf-8")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Cache-Control", "no-store")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Content-Security-Policy", ArtifactViewPolicy)
		http.ServeContent(writer, request, "", time.Time{}, bytes.NewReader(data))
	})
}

// read reads the page of a token, checked again: the folder may no longer
// be allowed.
func (service *ArtifactService) read(path string) ([]byte, error) {
	resolved, err := service.check(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(resolved) // #nosec G304 -- path checked by fsguard
	if err != nil {
		return nil, fmt.Errorf("artifacts: %w", err)
	}
	return data, nil
}
