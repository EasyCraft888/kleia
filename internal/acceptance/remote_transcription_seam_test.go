package acceptance_test

import (
	"net/http"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/ports"
)

// E38-2 seam: the only place the steps reach what E38-2 creates, the
// remote transcriber of internal/adapters/remotetranscriber. Before it
// existed, newRemoteTranscriber returned an error and every remote
// transcription scenario failed on it. The implementation replaced the
// body below, and only it, with:
//
//	return remotetranscriber.New(remotetranscriber.Options{
//		Provider: o.Provider, Model: o.Model, MaxUploadBytes: o.MaxUploadBytes,
//		Secrets: o.Secrets, HTTP: o.HTTP, Locator: o.Locator, Runner: o.Runner,
//	})
//
// (New's *Transcriber is a ports.Transcriber; a nil *Transcriber with an
// error must come back as a nil interface). Nothing else in the steps names
// the package.

// remoteTranscriberOptions are remotetranscriber.Options, field for field.
type remoteTranscriberOptions struct {
	Provider ports.ProviderConfig
	Model    string
	// MaxUploadBytes is the provider's upload limit; 0 is 25 MiB.
	MaxUploadBytes int64
	Secrets        ports.Secrets
	HTTP           *http.Client
	// Locator finds the system ffmpeg; Runner runs it.
	Locator ports.BinaryLocator
	Runner  ports.ProcessRunner
}

// newRemoteTranscriber builds the remote transcriber
// (remotetranscriber.New once it exists).
func newRemoteTranscriber(o remoteTranscriberOptions) (ports.Transcriber, error) {
	tr, err := remotetranscriber.New(remotetranscriber.Options{
		Provider: o.Provider, Model: o.Model, MaxUploadBytes: o.MaxUploadBytes,
		Secrets: o.Secrets, HTTP: o.HTTP, Locator: o.Locator, Runner: o.Runner,
	})
	if err != nil {
		return nil, err // a nil interface, never a nil *Transcriber in one
	}
	return tr, nil
}
