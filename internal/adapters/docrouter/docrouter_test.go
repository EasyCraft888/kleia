package docrouter_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// module is the module of the tests, "reader": it answers text, or fails
// with fail; asked counts its calls.
func module(text ports.ExtractedText, fail error, asked *int) docrouter.Module {
	return docrouter.Module{
		ID: "reader",
		Extract: func(context.Context, []byte, string) (ports.ExtractedText, error) {
			*asked++
			return text, fail
		},
	}
}

// chosen are the settings of a user who chose the module of the tests to
// read documents.
func chosen() ports.DocumentAnalysisSettings {
	return ports.DocumentAnalysisSettings{Provider: "reader"}
}

// gate is the gate of settings over module.
func gate(t *testing.T, settings ports.DocumentAnalysisSettings, module docrouter.Module) *docrouter.Router {
	t.Helper()
	router, err := docrouter.FromSettings(settings, module)
	if err != nil {
		t.Fatal(err)
	}
	return router
}

// notConfigured checks err is document_analysis.not_configured {type}.
func notConfigured(t *testing.T, err error, documentType string) {
	t.Helper()
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.DocumentAnalysisNotConfigured || coded.Params["type"] != documentType {
		t.Errorf("Extract failed with %v, want document_analysis.not_configured {type: %s}", err, documentType)
	}
}

func TestTypeOf(t *testing.T) {
	for mediaType, want := range map[string]ports.DocumentType{
		"application/pdf":                         ports.DocumentPDF,
		"Application/PDF; charset=binary":         ports.DocumentPDF,
		"image/tiff":                              ports.DocumentImage,
		"application/vnd.oasis.opendocument.text": ports.DocumentOffice,
		"application/epub+zip":                    ports.DocumentEbook,
		"text/plain; charset=utf-8":               ports.DocumentOther,
		"":                                        ports.DocumentOther,
	} {
		if got := docrouter.TypeOf(mediaType); got != want {
			t.Errorf("TypeOf(%q) = %q, want %q", mediaType, got, want)
		}
	}
}

func TestFromSettingsRefusesAModuleRegisteredWrong(t *testing.T) {
	var asked int
	reader := module(ports.ExtractedText{}, nil, &asked)
	for name, wrong := range map[string]docrouter.Module{
		"no id":         {Extract: reader.Extract},
		"no extraction": {ID: "reader"},
	} {
		if _, err := docrouter.FromSettings(chosen(), wrong); err == nil {
			t.Errorf("%s: FromSettings accepted the module", name)
		}
	}
}

// The module the user chose reads, and its text carries its id.
func TestTheModuleReadsOnceChosen(t *testing.T) {
	var asked int
	reader := module(ports.ExtractedText{Text: "text"}, nil, &asked)
	got, err := gate(t, chosen(), reader).Extract(context.Background(), nil, "application/pdf")
	if err != nil || got.Text != "text" || got.Module != "reader" || asked != 1 {
		t.Errorf("Extract = %+v, %v (asked %d), want the text of the module", got, err, asked)
	}
}

// A module the user did not choose is never asked, whatever the consents:
// every type is document_analysis.not_configured with its type.
func TestAModuleNotChosenReadsNothing(t *testing.T) {
	for name, settings := range map[string]ports.DocumentAnalysisSettings{
		"no choice":        {},
		"another provider": {Provider: "cloud"},
		"a consent alone":  {ConsentedAt: map[string]time.Time{"reader": time.Unix(1, 0)}},
	} {
		var asked int
		router := gate(t, settings, module(ports.ExtractedText{Text: "text"}, nil, &asked))
		for mediaType, want := range map[string]string{"application/pdf": "pdf", "image/png": "image", "text/plain": "other"} {
			_, err := router.Extract(context.Background(), nil, mediaType)
			notConfigured(t, err, want)
		}
		if asked != 0 {
			t.Errorf("%s: the module was asked %d times", name, asked)
		}
	}
}

// A remote module reads nothing until the user consented to it, even
// chosen; once consented, it reads.
func TestARemoteModuleReadsOnlyOnceConsented(t *testing.T) {
	var asked int
	cloud := module(ports.ExtractedText{Text: "cloud text"}, nil, &asked)
	cloud.Remote = true
	settings := chosen()
	_, err := gate(t, settings, cloud).Extract(context.Background(), nil, "application/pdf")
	notConfigured(t, err, "pdf")
	if asked != 0 {
		t.Fatalf("the remote module was asked %d times without consent", asked)
	}
	settings.ConsentedAt = map[string]time.Time{"reader": time.Unix(1, 0)}
	if got, err := gate(t, settings, cloud).Extract(context.Background(), nil, "application/pdf"); err != nil || got.Module != "reader" || asked != 1 {
		t.Errorf("Extract = %+v, %v (asked %d), want the consented remote module", got, err, asked)
	}
}

// A type the module does not read is not configured, the module unasked.
func TestATypeTheModuleDoesNotReadIsNotConfigured(t *testing.T) {
	var asked int
	reader := module(ports.ExtractedText{Text: "text"}, nil, &asked)
	reader.Supports = func(documentType ports.DocumentType) bool { return documentType == ports.DocumentPDF }
	router := gate(t, chosen(), reader)
	_, err := router.Extract(context.Background(), nil, "image/png")
	notConfigured(t, err, "image")
	if asked != 0 {
		t.Errorf("the module was asked %d times for a type it does not read", asked)
	}
	if _, err := router.Extract(context.Background(), nil, "application/pdf"); err != nil || asked != 1 {
		t.Errorf("Extract failed with %v (asked %d), want the PDF read", err, asked)
	}
}

// A module that is not configured makes the type not configured, its
// failure kept.
func TestAModuleNotConfiguredIsNotConfigured(t *testing.T) {
	var asked int
	router := gate(t, chosen(), module(ports.ExtractedText{}, ports.ErrModuleNotConfigured, &asked))
	_, err := router.Extract(context.Background(), nil, "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	notConfigured(t, err, "office")
	if !errors.Is(err, ports.ErrModuleNotConfigured) || asked != 1 {
		t.Errorf("err %v (asked %d), want the module's failure kept", err, asked)
	}
}

// A document the module finds no text in comes back textless, with the
// pages it counted: the page limit of the attachments still holds for a
// scan.
func TestATextlessDocumentKeepsItsPageCount(t *testing.T) {
	var asked int
	router := gate(t, chosen(), module(ports.ExtractedText{Pages: make([]string, 4)}, ports.ErrDocumentNoText, &asked))
	got, err := router.Extract(context.Background(), nil, "application/pdf")
	if err != nil || len(got.Pages) != 4 || got.Module != "reader" {
		t.Fatalf("Extract = %+v, %v, want the 4 empty pages of the module", got, err)
	}
	limits := func() ports.AttachmentLimits { return ports.AttachmentLimits{MaxPDFPages: 3} }
	keeper := attachment.NewKeeper(nil, nil, limits, attachment.WithTextExtractor(router))
	_, err = keeper.Register(context.Background(), attachment.File{Name: "scan.pdf", Data: []byte("%PDF-1.7\n")})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.AttachmentTooManyPages || coded.Params["pages"] != "4" {
		t.Errorf("Register failed with %v, want attachment.too_many_pages pages=4", err)
	}
}

// Any other failure of the module is the answer.
func TestAnotherFailureIsReturnedAsIs(t *testing.T) {
	for name, failure := range map[string]error{
		"encrypted":  ports.ErrDocumentEncrypted,
		"unreadable": ports.ErrDocumentUnreadable,
		"cancelled":  context.Canceled,
	} {
		var asked int
		router := gate(t, chosen(), module(ports.ExtractedText{}, failure, &asked))
		if _, err := router.Extract(context.Background(), nil, "application/pdf"); !errors.Is(err, failure) {
			t.Errorf("%s: Extract failed with %v, want %v", name, err, failure)
		}
	}
}

func TestACancelledReadDoesNotAskTheModule(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var asked int
	router := gate(t, chosen(), module(ports.ExtractedText{Text: "text"}, nil, &asked))
	if _, err := router.Extract(ctx, nil, "application/pdf"); !errors.Is(err, context.Canceled) || asked != 0 {
		t.Errorf("Extract failed with %v (asked %d), want context.Canceled, the module unasked", err, asked)
	}
}
