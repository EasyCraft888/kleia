package acceptance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the spreadsheet artifact (F7-7, ADR 0088, "The Office kinds"), in
// the world of code-files.feature: the code engine is the codetest double,
// which saves under /out a small valid workbook the scenario names by its
// sheets; code.run, artifact.create and artifact.update run through the real
// security core, file system and store.

// spreadsheetNames are the sheet names of a workbook as the scenario lists
// them, "Expenses, Income".
func spreadsheetNames(list string) []string {
	var names []string
	for name := range strings.SplitSeq(list, ",") {
		names = append(names, strings.TrimSpace(name))
	}
	return names
}

// spreadsheetWorkbook is a minimal valid .xlsx (SpreadsheetML) package with
// these sheets, each holding its name in A1. Its entries are written in a
// fixed order with no time, so the same sheets give the same bytes.
func spreadsheetWorkbook(sheets []string) ([]byte, error) {
	var types, sheetList, relations strings.Builder
	types.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`)
	relations.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	entries := []struct{ name, content string }{}
	for index, sheet := range sheets {
		number := index + 1
		var escaped bytes.Buffer
		if err := xml.EscapeText(&escaped, []byte(sheet)); err != nil {
			return nil, err
		}
		fmt.Fprintf(&types, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, number)
		fmt.Fprintf(&sheetList, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, escaped.String(), number, number)
		fmt.Fprintf(&relations, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, number, number)
		entries = append(entries, struct{ name, content string }{
			fmt.Sprintf("xl/worksheets/sheet%d.xml", number),
			`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
				`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
				`<sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>` + escaped.String() + `</t></is></c></row></sheetData></worksheet>`,
		})
	}
	types.WriteString(`</Types>`)
	relations.WriteString(`</Relationships>`)
	entries = append([]struct{ name, content string }{
		{"[Content_Types].xml", types.String()},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
			`</Relationships>`},
		{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" ` +
			`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
			`<sheets>` + sheetList.String() + `</sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", relations.String()},
	}, entries...)

	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for _, entry := range entries {
		writer, err := archive.CreateHeader(&zip.FileHeader{Name: entry.name, Method: zip.Deflate})
		if err != nil {
			return nil, err
		}
		if _, err := writer.Write([]byte(entry.content)); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// spreadsheetSheets are the sheet names a .xlsx file declares, read as a
// spreadsheet application reads them: the package, then its workbook part.
func spreadsheetSheets(data []byte) ([]string, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("not a workbook package: %w", err)
	}
	file, err := archive.Open("xl/workbook.xml")
	if err != nil {
		return nil, fmt.Errorf("a package without its workbook: %w", err)
	}
	defer func() { _ = file.Close() }()
	var workbook struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.NewDecoder(file).Decode(&workbook); err != nil {
		return nil, fmt.Errorf("a workbook part that does not parse: %w", err)
	}
	var names []string
	for _, sheet := range workbook.Sheets {
		names = append(names, sheet.Name)
	}
	return names, nil
}

// spreadsheet is the state of a scenario of spreadsheet.feature.
type spreadsheet struct {
	// made are the records of the spreadsheets the model made, by name, and
	// written the bytes Kleia wrote for them.
	made    map[string]ports.Artifact
	written map[string][]byte
}

func initSpreadsheet(sc *godog.ScenarioContext, current func() *artifactWorld, code func() *codeFiles) {
	var sheet *spreadsheet
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		sheet = &spreadsheet{made: map[string]ports.Artifact{}, written: map[string][]byte{}}
		return ctx, nil
	})
	saves := func(name, sheets string) error {
		data, err := spreadsheetWorkbook(spreadsheetNames(sheets))
		if err != nil {
			return err
		}
		code().written[name] = data
		return nil
	}

	// The workbooks.
	step(sc, `^the code saves the workbook "([^"]+)" with the sheets "([^"]+)" under /out$`, saves)
	step(sc, `^the model made the spreadsheet "([^"]+)" with the sheets "([^"]+)"$`, func(ctx context.Context, name, sheets string) error {
		world := current()
		if err := saves(name, sheets); err != nil {
			return err
		}
		if err := code().ran(ctx, world, "build()", "", name); err != nil {
			return err
		}
		if err := code().createArtifact(ctx, world, name, name); err != nil {
			return err
		}
		if _, err := world.succeeded(); err != nil {
			return err
		}
		record, err := world.recordOf(ctx, name)
		if err != nil {
			return fmt.Errorf("the record of %s: %w", name, err)
		}
		sheet.made[name] = record
		sheet.written[name], err = os.ReadFile(filepath.Join(world.artifacts, name))
		return err
	})
	step(sc, `^the user saved "([^"]+)" in their spreadsheet application with the sheets "([^"]+)"$`, func(name, sheets string) error {
		data, err := spreadsheetWorkbook(spreadsheetNames(sheets))
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(current().artifacts, name), data, 0o600)
	})

	// The outcome.
	step(sc, `^the code was given "([^"]+)" under /in as Kleia wrote it$`, func(name string) error {
		written, ok := sheet.written[name]
		if !ok {
			return fmt.Errorf("Kleia wrote no spreadsheet %s", name)
		}
		runs := code().engine.Runs()
		if len(runs) == 0 {
			return fmt.Errorf("the code engine was given no run")
		}
		given, ok := codeInputs(runs[len(runs)-1])[name]
		if !ok || !bytes.Equal(given, written) {
			return fmt.Errorf("the last run was given %d bytes as %s under /in (found %t), want the %d bytes Kleia wrote", len(given), name, ok, len(written))
		}
		return nil
	})
	step(sc, `^the spreadsheet is changed without asking the user$`, func() error {
		world := current()
		if _, err := world.succeeded(); err != nil {
			return err
		}
		if requests := world.approver.Requests(); len(requests) > 0 {
			return fmt.Errorf("the user was asked to confirm %s", requests[0].Tool)
		}
		return nil
	})
	step(sc, `^the artifacts folder holds the workbook "([^"]+)" with the sheets "([^"]+)"$`, func(name, sheets string) error {
		world := current()
		if finished, err := world.last(); err == nil && finished.Status != command.StatusSuccess {
			return fmt.Errorf("status %s: %s (error %s)", finished.Status, finished.Result, artifactErrorText(finished))
		}
		data, err := os.ReadFile(filepath.Join(world.artifacts, name))
		if err != nil {
			return err
		}
		found, err := spreadsheetSheets(data)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if want := spreadsheetNames(sheets); !slices.Equal(found, want) {
			return fmt.Errorf("%s holds the sheets %q, want %q", name, found, want)
		}
		return nil
	})
	step(sc, `^Kleia keeps a record of "([^"]+)" of kind "([^"]+)", from the conversation "([^"]+)", with the hash of its file, (contaminated|not contaminated)$`,
		func(ctx context.Context, name, kind, conversation, contamination string) error {
			world := current()
			if _, err := world.succeeded(); err != nil {
				return err
			}
			data, err := os.ReadFile(filepath.Join(world.artifacts, name))
			if err != nil {
				return err
			}
			record, err := world.recordOf(ctx, name)
			if err != nil {
				return fmt.Errorf("the record of %s: %w", name, err)
			}
			if record.ID == "" || string(record.Kind) != kind || string(record.Conversation) != conversation ||
				record.Hash != artifactHash(string(data)) || record.Contaminated != (contamination == "contaminated") {
				return fmt.Errorf("record %+v, want the kind %s, the conversation %s, the hash %s, %s",
					record, kind, conversation, artifactHash(string(data)), contamination)
			}
			return nil
		})
	step(sc, `^the card of the call names "([^"]+)" of kind "([^"]+)" and the size of its file, with the id of its record$`,
		func(ctx context.Context, name, kind string) error {
			world := current()
			card, err := world.card()
			if err != nil {
				return err
			}
			path := filepath.Join(world.artifacts, name)
			info, err := os.Stat(path)
			if err != nil {
				return err
			}
			record, err := world.recordOf(ctx, name)
			if err != nil {
				return err
			}
			if card.Name != name || card.Kind != kind || card.Size != info.Size() || card.Path != path || card.ID != record.ID {
				return fmt.Errorf("card %+v, want %s of kind %s, %d bytes, record %s", card, name, kind, info.Size(), record.ID)
			}
			return nil
		})
	step(sc, `^the call shows the spreadsheet "([^"]+)" as changed, still under the record it was made with, now with the hash of its file$`,
		func(ctx context.Context, name string) error {
			world := current()
			made, ok := sheet.made[name]
			if !ok {
				return fmt.Errorf("the model made no spreadsheet %s", name)
			}
			card, err := world.card()
			if err != nil {
				return err
			}
			if !card.Changed || card.ID != made.ID || card.Name != name || card.Kind != string(ports.ArtifactSpreadsheet) {
				return fmt.Errorf("card %+v, want %s changed, with the record %s", card, name, made.ID)
			}
			data, err := os.ReadFile(filepath.Join(world.artifacts, name))
			if err != nil {
				return err
			}
			record, err := world.recordOf(ctx, name)
			if err != nil {
				return err
			}
			if record.ID != made.ID || record.Hash != artifactHash(string(data)) || record.Conversation != made.Conversation ||
				!record.CreatedAt.Equal(made.CreatedAt) {
				return fmt.Errorf("record %+v, made as %+v, want the hash %s", record, made, artifactHash(string(data)))
			}
			return nil
		})
}
