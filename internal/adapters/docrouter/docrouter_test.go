package docrouter_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// module is a module of the tests: it answers text, or fails with fail;
// asked counts its calls.
func module(id string, text ports.ExtractedText, fail error, asked *int) docrouter.Module {
	return docrouter.Module{
		ID: id,
		Extract: func(context.Context, []byte, string) (ports.ExtractedText, error) {
			*asked++
			return text, fail
		},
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

func TestNewRefusesABadTable(t *testing.T) {
	ok := docrouter.Module{ID: "a", Extract: func(context.Context, []byte, string) (ports.ExtractedText, error) {
		return ports.ExtractedText{}, nil
	}}
	cases := map[string]struct {
		table   docrouter.Table
		modules []docrouter.Module
	}{
		"unknown module": {docrouter.Table{ports.DocumentPDF: {"b"}}, []docrouter.Module{ok}},
		"duplicate id":   {nil, []docrouter.Module{ok, ok}},
		"no id":          {nil, []docrouter.Module{{Extract: ok.Extract}}},
		"no extraction":  {nil, []docrouter.Module{{ID: "c"}}},
	}
	for name, testCase := range cases {
		if _, err := docrouter.New(testCase.table, testCase.modules...); err == nil {
			t.Errorf("%s: New accepted the table", name)
		}
	}
}

// A book's text is its chapters: a book of empty chapters has none, the
// next module is asked; the first with text in a chapter answers.
func TestABookHasTextOnlyInAChapter(t *testing.T) {
	var callsA, callsB int
	router, err := docrouter.New(docrouter.Table{ports.DocumentEbook: {"a", "b"}},
		module("a", ports.ExtractedText{Chapters: []ports.ExtractedChapter{{Title: "Empty", Text: " "}}}, nil, &callsA),
		module("b", ports.ExtractedText{Chapters: []ports.ExtractedChapter{{Title: "One", Text: "Text."}}}, nil, &callsB))
	if err != nil {
		t.Fatal(err)
	}
	got, err := router.Extract(context.Background(), nil, ports.EPUBMediaType)
	if err != nil || got.Module != "b" || len(got.Chapters) != 1 || callsA != 1 || callsB != 1 {
		t.Fatalf("got %+v, %v (asked a=%d b=%d), want the chapter of b", got, err, callsA, callsB)
	}
}

func TestEveryModuleFindingNoTextGivesTheLastTextlessResult(t *testing.T) {
	var callsA, callsB int
	router, err := docrouter.New(docrouter.Table{ports.DocumentPDF: {"a", "b"}},
		module("a", ports.ExtractedText{}, ports.ErrDocumentNoText, &callsA),
		module("b", ports.ExtractedText{Pages: []string{"", " "}}, nil, &callsB))
	if err != nil {
		t.Fatal(err)
	}
	got, err := router.Extract(context.Background(), nil, "application/pdf")
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if len(got.Pages) != 2 || got.Module != "b" || callsA != 1 || callsB != 1 {
		t.Errorf("got %+v (asked a=%d b=%d), want the 2 empty pages of b", got, callsA, callsB)
	}
}

// A textless result never replaces one with more pages: a reader that
// counts the empty pages of a scan, then an OCR that finds no text, keep
// the page count, and the page limit of the attachments still holds.
func TestATextlessResultKeepsTheHighestPageCount(t *testing.T) {
	var callsA, callsB int
	router, err := docrouter.New(docrouter.Table{ports.DocumentPDF: {"reader", "ocr"}},
		module("reader", ports.ExtractedText{Pages: make([]string, 4)}, nil, &callsA),
		module("ocr", ports.ExtractedText{}, ports.ErrDocumentNoText, &callsB))
	if err != nil {
		t.Fatal(err)
	}
	got, err := router.Extract(context.Background(), nil, "application/pdf")
	if err != nil || len(got.Pages) != 4 || got.Module != "reader" || callsB != 1 {
		t.Fatalf("Extract = %+v, %v (ocr asked %d), want the 4 empty pages of the reader", got, err, callsB)
	}
	limits := func() ports.AttachmentLimits { return ports.AttachmentLimits{MaxPDFPages: 3} }
	keeper := attachment.NewKeeper(nil, nil, limits, attachment.WithTextExtractor(router))
	_, err = keeper.Register(context.Background(), attachment.File{Name: "scan.pdf", Data: []byte("%PDF-1.7\n")})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.AttachmentTooManyPages || coded.Params["pages"] != "4" {
		t.Errorf("Register failed with %v, want attachment.too_many_pages pages=4", err)
	}
}

func TestEveryModuleNotConfiguredIsNotConfigured(t *testing.T) {
	var callsA, callsB int
	router, err := docrouter.New(docrouter.Table{ports.DocumentOffice: {"a", "b"}},
		module("a", ports.ExtractedText{}, ports.ErrModuleNotConfigured, &callsA),
		module("b", ports.ExtractedText{}, ports.ErrModuleNotConfigured, &callsB))
	if err != nil {
		t.Fatal(err)
	}
	_, err = router.Extract(context.Background(), nil, "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.DocumentAnalysisNotConfigured || coded.Params["type"] != "office" {
		t.Fatalf("Extract failed with %v, want document_analysis.not_configured type=office", err)
	}
	if !errors.Is(err, ports.ErrModuleNotConfigured) || callsA != 1 || callsB != 1 {
		t.Errorf("err %v (asked a=%d b=%d), want both modules tried and their failures kept", err, callsA, callsB)
	}
}

func TestACancelledReadAsksNoFurtherModule(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var callsB int
	router, err := docrouter.New(docrouter.Table{ports.DocumentPDF: {"a", "b"}},
		docrouter.Module{ID: "a", Extract: func(context.Context, []byte, string) (ports.ExtractedText, error) {
			cancel()
			return ports.ExtractedText{}, ports.ErrModuleNotConfigured
		}},
		module("b", ports.ExtractedText{Text: "text"}, nil, &callsB))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := router.Extract(ctx, nil, "application/pdf"); !errors.Is(err, context.Canceled) {
		t.Errorf("Extract failed with %v, want context.Canceled", err)
	}
	if callsB != 0 {
		t.Errorf("the module b was asked %d times after the cancellation", callsB)
	}
}

func TestAModuleCancelledMidReadIsReturnedAsIs(t *testing.T) {
	var callsA, callsB int
	router, err := docrouter.New(docrouter.Table{ports.DocumentPDF: {"a", "b"}},
		module("a", ports.ExtractedText{}, context.Canceled, &callsA),
		module("b", ports.ExtractedText{Text: "text"}, nil, &callsB))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := router.Extract(context.Background(), nil, "application/pdf"); !errors.Is(err, context.Canceled) || callsB != 0 {
		t.Errorf("Extract failed with %v (b asked %d), want context.Canceled, b untried", err, callsB)
	}
}

// With no table in the settings, the default one sends no type to any
// module (E38-18): a registered module is never asked, every type is
// document_analysis.not_configured with its type.
func TestFromSettingsWithNoTableReadsNothing(t *testing.T) {
	var asked int
	reader := module("reader", ports.ExtractedText{Text: "text"}, nil, &asked)
	router, dropped, err := docrouter.FromSettings(ports.DocumentAnalysisSettings{}, reader)
	if err != nil || len(dropped) != 0 {
		t.Fatalf("FromSettings = %v, dropped %v", err, dropped)
	}
	for mediaType, want := range map[string]string{"application/pdf": "pdf", "image/png": "image", "text/plain": "other"} {
		_, err := router.Extract(context.Background(), nil, mediaType)
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.DocumentAnalysisNotConfigured || coded.Params["type"] != want {
			t.Errorf("%s read %v, want document_analysis.not_configured {type: %s}", mediaType, err, want)
		}
	}
	if asked != 0 {
		t.Errorf("the module was asked %d times under the default table", asked)
	}
}

// A remote module reads nothing until the user consented to it: the next
// module of the type is asked, and a type with only that module is not
// configured; once consented, it reads.
func TestFromSettingsRunsARemoteModuleOnlyOnceConsented(t *testing.T) {
	var remote, local int
	cloud := module("cloud", ports.ExtractedText{Text: "cloud text"}, nil, &remote)
	cloud.Remote = true
	reader := module("reader", ports.ExtractedText{Text: "local text"}, nil, &local)
	settings := ports.DocumentAnalysisSettings{Routes: map[ports.DocumentType][]string{
		ports.DocumentPDF:   {"cloud", "reader"},
		ports.DocumentImage: {"cloud"},
	}}
	router, _, err := docrouter.FromSettings(settings, cloud, reader)
	if err != nil {
		t.Fatal(err)
	}
	got, err := router.Extract(context.Background(), nil, "application/pdf")
	if err != nil || got.Module != "reader" || remote != 0 {
		t.Fatalf("Extract = %+v, %v (remote asked %d), want the local reader, the remote module untouched", got, err, remote)
	}
	_, err = router.Extract(context.Background(), nil, "image/png")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.DocumentAnalysisNotConfigured || remote != 0 {
		t.Fatalf("Extract failed with %v (remote asked %d), want document_analysis.not_configured", err, remote)
	}
	settings.ConsentedAt = map[string]time.Time{"cloud": time.Unix(1, 0)}
	if router, _, err = docrouter.FromSettings(settings, cloud, reader); err != nil {
		t.Fatal(err)
	}
	if got, err := router.Extract(context.Background(), nil, "application/pdf"); err != nil || got.Module != "cloud" || remote != 1 {
		t.Errorf("Extract = %+v, %v (remote asked %d), want the consented remote module", got, err, remote)
	}
}

// An id the table names that is no module is dropped from its type, which
// then follows the usual rule, and reported.
func TestFromSettingsDropsAnUnknownModule(t *testing.T) {
	var asked int
	reader := module("reader", ports.ExtractedText{Text: "text"}, nil, &asked)
	settings := ports.DocumentAnalysisSettings{Routes: map[ports.DocumentType][]string{
		ports.DocumentPDF:    {"gone", "reader"},
		ports.DocumentOffice: {"gone"},
	}}
	router, dropped, err := docrouter.FromSettings(settings, reader)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(dropped, []string{"pdf/gone", "office/gone"}) {
		t.Errorf("dropped %v", dropped)
	}
	if got, err := router.Extract(context.Background(), nil, "application/pdf"); err != nil || got.Module != "reader" {
		t.Errorf("Extract = %+v, %v, want the next module", got, err)
	}
	_, err = router.Extract(context.Background(), nil, "application/vnd.oasis.opendocument.text")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.DocumentAnalysisNotConfigured {
		t.Errorf("Extract failed with %v, want document_analysis.not_configured", err)
	}
}
