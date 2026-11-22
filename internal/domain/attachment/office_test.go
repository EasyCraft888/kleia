package attachment_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

const (
	mediaXlsx = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	mediaDocx = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
)

func TestCapSheets(t *testing.T) {
	text := "## Sales\n\n| Item | Qty |\n| --- | --- |\n| a | 1 |\n| b | 2 |\n| c | 3 |\n\n" +
		"## Q\\*1\n\n| X |\n| --- |\n| x |\n\n" +
		"## Tail\n\n| Y |\n| --- |\n| 1 |\n| 2 |\n| 3 |"
	got, cuts := attachment.CapSheets(text, 2)
	want := "## Sales\n\n| Item | Qty |\n| --- | --- |\n| a | 1 |\n| b | 2 |\n\n[sheet \"Sales\" truncated: 2 of 3 rows]\n\n" +
		"## Q\\*1\n\n| X |\n| --- |\n| x |\n\n" +
		"## Tail\n\n| Y |\n| --- |\n| 1 |\n| 2 |\n\n[sheet \"Tail\" truncated: 2 of 3 rows]\n"
	if got != want {
		t.Errorf("text\n%s\nwant\n%s", got, want)
	}
	if wantCuts := []ports.SheetCut{{Sheet: "Sales", Shown: 2, Total: 3}, {Sheet: "Tail", Shown: 2, Total: 3}}; !reflect.DeepEqual(cuts, wantCuts) {
		t.Errorf("cuts %+v", cuts)
	}
	// Within the limit, or the default limit: untouched.
	if got, cuts := attachment.CapSheets(text, 0); got != text || cuts != nil {
		t.Errorf("default limit: %q %+v", got, cuts)
	}
	// The name of a sheet is shown without the escapes of its heading.
	_, cuts = attachment.CapSheets("## Q\\*1 \\\\ \\a\n\n| X |\n| --- |\n| x |\n| y |\n", 1)
	if len(cuts) != 1 || cuts[0].Sheet != `Q*1 \ \a` {
		t.Errorf("escaped name: %+v", cuts)
	}
	if attachment.SheetMarker(`a "b"`, 1, 2) != `[sheet "a \"b\"" truncated: 1 of 2 rows]` {
		t.Error("the name is quoted in the marker")
	}
}

func TestIsSpreadsheet(t *testing.T) {
	for mediaType, want := range map[string]bool{
		mediaXlsx: true, "application/vnd.oasis.opendocument.spreadsheet; x=y": true,
		mediaDocx: false, "application/pdf": false,
	} {
		if attachment.IsSpreadsheet(mediaType) != want {
			t.Errorf("%s: %v", mediaType, !want)
		}
	}
	if !attachment.IsDocument(ports.AttachmentOffice) {
		t.Error("an office document is read as text")
	}
}

// compoundFile is the start of a Compound File container naming these
// streams in its directory.
func compoundFile(streams ...string) []byte {
	b := append([]byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), make([]byte, 504)...)
	for _, s := range append([]string{"Root Entry"}, streams...) {
		entry := make([]byte, 128)
		for i := range len(s) {
			entry[2*i] = s[i]
		}
		b = append(b, entry...)
	}
	return b
}

// Legacy and encrypted Office documents, macro-enabled ones and any other
// Compound File are refused when attached, with their own codes.
func TestOfficeRefusals(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"letter.doc", compoundFile("WordDocument", "1Table"), "attachment.legacy_office map[format:doc name:letter.doc]"},
		{"budget.xls", compoundFile("Workbook"), "attachment.legacy_office map[format:xls name:budget.xls]"},
		{"old.xls", compoundFile("Book"), "attachment.legacy_office map[format:xls name:old.xls]"},
		{"deck.ppt", compoundFile("PowerPoint Document"), "attachment.legacy_office map[format:ppt name:deck.ppt]"},
		{"secret.docx", compoundFile("EncryptionInfo", "EncryptedPackage"), "attachment.encrypted map[name:secret.docx]"},
		{"mail.msg", compoundFile("__substg1.0_0037001F"), "attachment.unsupported_type map[mediaType:application/x-ole-storage name:mail.msg]"},
		// The extension names the format when it names one.
		{"renamed.xls", compoundFile("WordDocument"), "attachment.legacy_office map[format:xls name:renamed.xls]"},
		{"OLD.DOC", compoundFile("__substg1.0_0037001F"), "attachment.legacy_office map[format:doc name:OLD.DOC]"},
		{"report.odt", zipped(t, "mimetype", "application/vnd.oasis.opendocument.text", "content.xml", "<o/>", "Basic/Standard/Module1.xml", "Sub Main"),
			"attachment.unsupported_type map[mediaType:application/vnd.oasis.opendocument.text.macroEnabled name:report.odt]"},
		{"sheet.ods", zipped(t, "mimetype", "application/vnd.oasis.opendocument.spreadsheet", "Scripts/python/x.py", "print()"),
			"attachment.unsupported_type map[mediaType:application/vnd.oasis.opendocument.spreadsheet.macroEnabled name:sheet.ods]"},
		{"letter.docm", zipped(t, "[Content_Types].xml", "application/vnd.ms-word.document.macroEnabled.main+xml"),
			"attachment.unsupported_type map[mediaType:application/vnd.ms-word.document.macroEnabled.12 name:letter.docm]"},
		{"budget.xlsm", zipped(t, "[Content_Types].xml", "application/vnd.ms-excel.sheet.macroEnabled.main+xml"),
			"attachment.unsupported_type map[mediaType:application/vnd.ms-excel.sheet.macroEnabled.12 name:budget.xlsm]"},
		{"deck.pptm", zipped(t, "[Content_Types].xml", "application/vnd.ms-powerpoint.presentation.macroEnabled.main+xml"),
			"attachment.unsupported_type map[mediaType:application/vnd.ms-powerpoint.presentation.macroEnabled.12 name:deck.pptm]"},
	} {
		blobs := &memBlobs{blobs: map[string][]byte{}}
		_, err := attachment.Add(ctx, blobs, ports.AttachmentLimits{}, nil, attachment.File{Name: tc.name, Data: tc.data})
		if codeOf(err) != tc.want {
			t.Errorf("%s: %v, want %s", tc.name, err, tc.want)
		}
		if len(blobs.blobs) != 0 {
			t.Errorf("%s: stored", tc.name)
		}
	}
}

func TestTheTextOfAnOfficeDocument(t *testing.T) {
	ctx := context.Background()
	sheet := &scriptedExtractor{text: ports.ExtractedText{Text: "## S\n\n| A |\n| --- |\n| 1 |\n| 2 |\n"}}
	xlsx := ports.AttachmentPart{Name: "s.xlsx", MediaType: mediaXlsx, Kind: ports.AttachmentOffice}
	doc, err := attachment.ReadDocument(ctx, sheet, ports.AttachmentLimits{MaxSheetRows: 1}, xlsx, nil)
	if err != nil || !strings.Contains(doc.Text, "[sheet \"S\" truncated: 1 of 2 rows]") || len(doc.Sheets) != 1 {
		t.Errorf("spreadsheet: %+v, %v", doc, err)
	}
	// A document is not cut, and an empty one is sent as it is.
	docx := ports.AttachmentPart{Name: "l.docx", MediaType: mediaDocx, Kind: ports.AttachmentOffice}
	if doc, err := attachment.ReadDocument(ctx, sheet, ports.AttachmentLimits{MaxSheetRows: 1}, docx, nil); err != nil || doc.Text != sheet.text.Text || doc.Sheets != nil {
		t.Errorf("document: %+v, %v", doc, err)
	}
	if doc, err := attachment.ReadDocument(ctx, &scriptedExtractor{}, ports.AttachmentLimits{}, docx, nil); err != nil || doc.Text != "" {
		t.Errorf("empty: %+v, %v", doc, err)
	}
	for _, tc := range []struct {
		x    ports.TextExtractor
		want string
	}{
		{nil, "attachment.kind_not_supported map[kind:office name:l.docx]"},
		{&scriptedExtractor{err: ports.ErrDocumentUnreadable}, "attachment.office_unreadable map[name:l.docx]"},
		{&scriptedExtractor{err: ports.ErrDocumentEncrypted}, "attachment.encrypted map[name:l.docx]"},
	} {
		if _, err := attachment.ReadDocument(ctx, tc.x, ports.AttachmentLimits{}, docx, nil); codeOf(err) != tc.want {
			t.Errorf("%v, want %s", err, tc.want)
		}
	}
}

// An Office document is opened when attached: one the extractor cannot
// read, or protected by a password, is refused at once.
func TestAnOfficeDocumentIsInspectedWhenRegistered(t *testing.T) {
	ctx := context.Background()
	data := zipped(t, "[Content_Types].xml", "wordprocessingml.document.main")
	keeper := func(x ports.TextExtractor) *attachment.Keeper {
		return attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Now()), nil, attachment.WithTextExtractor(x))
	}
	x := &scriptedExtractor{text: ports.ExtractedText{Text: "# Letter\n"}}
	parts, err := keeper(x).Register(ctx, attachment.File{Name: "letter.docx", Data: data})
	if err != nil || parts[0].Kind != ports.AttachmentOffice || parts[0].Pages != 0 || x.calls != 1 {
		t.Fatalf("%+v, %v (%d calls)", parts, err, x.calls)
	}
	if _, err := keeper(&scriptedExtractor{err: ports.ErrDocumentUnreadable}).Register(ctx, attachment.File{Name: "broken.docx", Data: data}); codeOf(err) != "attachment.office_unreadable map[name:broken.docx]" {
		t.Errorf("unreadable: %v", err)
	}
	if _, err := keeper(&scriptedExtractor{err: ports.ErrDocumentEncrypted}).Register(ctx, attachment.File{Name: "secret.odt", Data: data}); codeOf(err) != "attachment.encrypted map[name:secret.odt]" {
		t.Errorf("encrypted: %v", err)
	}
	// An oversized file is refused before it is opened.
	counted := &scriptedExtractor{text: ports.ExtractedText{Text: "x"}}
	small := attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Now()), func() ports.AttachmentLimits { return ports.AttachmentLimits{MaxFileBytes: 10} },
		attachment.WithTextExtractor(counted))
	if _, err := small.Register(ctx, attachment.File{Name: "big.docx", Data: data}); codeOf(err) == "" || counted.calls != 0 {
		t.Errorf("oversized: %v, %d extractions", err, counted.calls)
	}
	if attachment.EffectiveLimits(ports.AttachmentLimits{}).MaxSheetRows != attachment.DefaultMaxSheetRows || attachment.DefaultMaxSheetRows != 1000 {
		t.Error("the row limit has a default")
	}
}

// The text a model reads of an Office document is measured when it is
// attached, its sheets cut: its tokens are estimated by its text, not by the
// size of its zip (E17-15).
func TestAnOfficeDocumentIsMeasuredByTheTextAModelReads(t *testing.T) {
	ctx := context.Background()
	sheet := "## S\n\n| A |\n| --- |\n" + strings.Repeat("| row of the sheet |\n", 40)
	x := &scriptedExtractor{text: ports.ExtractedText{Text: sheet}}
	limits := ports.AttachmentLimits{MaxSheetRows: 1}
	k := attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Now()), func() ports.AttachmentLimits { return limits },
		attachment.WithTextExtractor(x))
	data := zipped(t, "[Content_Types].xml", "spreadsheetml.sheet.main")
	parts, err := k.Register(ctx, attachment.File{Name: "s.xlsx", Data: data})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := attachment.ReadDocument(ctx, x, limits, parts[0], data)
	if err != nil || len(doc.Text) >= len(sheet) || parts[0].TextBytes != int64(len(doc.Text)) {
		t.Fatalf("text bytes %d, want %d (%v)", parts[0].TextBytes, len(doc.Text), err)
	}
	est := attachment.Estimator{Caps: ports.Capabilities{ContextWindow: 200_000}}
	if got := est.Tokens(parts[0]); got != attachment.TextTokens(int64(len(doc.Text))) {
		t.Errorf("estimated %d tokens", got)
	}
}
