package acceptance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the Word document artifact (F7-8, ADR 0088, "The Office kinds"),
// in the world of the files in and out of the code tool: the codetest engine
// writes under /out a small valid Word document, built here, and the model
// makes it an artifact or replaces one with it through the real security
// core, file system and store.

// documentWritten is the time every part of a test document is dated, so
// the same heading always gives the same bytes, and the same hash.
var documentWritten = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

// documentParts are the parts of a minimal Word document (OOXML): its
// content types, its package relationships, its body and its styles, the
// heading in the built-in "Heading 1" style.
func documentParts(heading string) ([][2]string, error) {
	var escaped bytes.Buffer
	if err := xml.EscapeText(&escaped, []byte(heading)); err != nil {
		return nil, err
	}
	const header = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	const wordNamespace = `http://schemas.openxmlformats.org/wordprocessingml/2006/main`
	return [][2]string{
		{"[Content_Types].xml", header +
			`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
			`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
			`</Types>`},
		{"_rels/.rels", header +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
			`</Relationships>`},
		{"word/_rels/document.xml.rels", header +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
			`</Relationships>`},
		{"word/document.xml", header +
			`<w:document xmlns:w="` + wordNamespace + `"><w:body>` +
			`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t xml:space="preserve">` + escaped.String() + `</w:t></w:r></w:p>` +
			`<w:p><w:r><w:t>Written by the code.</w:t></w:r></w:p>` +
			`</w:body></w:document>`},
		{"word/styles.xml", header +
			`<w:styles xmlns:w="` + wordNamespace + `">` +
			`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:basedOn w:val="Normal"/>` +
			`<w:pPr><w:outlineLvl w:val="0"/></w:pPr><w:rPr><w:b/><w:sz w:val="32"/></w:rPr></w:style>` +
			`</w:styles>`},
	}, nil
}

// wordDocument is the Word document the code writes with the heading given:
// always the same bytes for the same heading.
func wordDocument(heading string) ([]byte, error) {
	parts, err := documentParts(heading)
	if err != nil {
		return nil, err
	}
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, part := range parts {
		entry, err := writer.CreateHeader(&zip.FileHeader{Name: part[0], Method: zip.Deflate, Modified: documentWritten})
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(entry, part[1]); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return archive.Bytes(), nil
}

// documentHeading is the first paragraph in the "Heading 1" style of a Word
// document, read back from its body.
func documentHeading(data []byte) (string, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("not a Word document: %w", err)
	}
	body, err := archive.Open("word/document.xml")
	if err != nil {
		return "", fmt.Errorf("not a Word document: %w", err)
	}
	defer func() { _ = body.Close() }()
	var document struct {
		Paragraphs []struct {
			Style struct {
				Value string `xml:"val,attr"`
			} `xml:"pPr>pStyle"`
			Texts []string `xml:"r>t"`
		} `xml:"body>p"`
	}
	if err := xml.NewDecoder(body).Decode(&document); err != nil {
		return "", fmt.Errorf("the body of the Word document: %w", err)
	}
	for _, paragraph := range document.Paragraphs {
		if paragraph.Style.Value == "Heading1" {
			return strings.Join(paragraph.Texts, ""), nil
		}
	}
	return "", errors.New("the Word document has no heading")
}

// documentHash is the hash of the Word document with the heading given.
func documentHash(heading string) (string, error) {
	data, err := wordDocument(heading)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// isDocument checks that data is, byte for byte, the Word document with the
// heading given.
func isDocument(data []byte, heading string) error {
	read, err := documentHeading(data)
	if err != nil {
		return err
	}
	if read != heading {
		return fmt.Errorf("the document has the heading %q, want %q", read, heading)
	}
	want, err := wordDocument(heading)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, want) {
		return fmt.Errorf("the document is not the file the code wrote: %d bytes, want %d", len(data), len(want))
	}
	return nil
}

func initDocumentArtifact(sc *godog.ScenarioContext, current func() *artifactWorld, codeOf func() *codeFiles) {
	// made is the record of the document as the model made it, to tell it
	// from a new one.
	var made ports.Artifact
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		made = ports.Artifact{}
		return ctx, nil
	})

	// What the code writes, and what the user did.
	step(sc, `^the code writes the document "([^"]+)" with the heading "([^"]*)" under /out$`, func(name, heading string) error {
		data, err := wordDocument(heading)
		if err != nil {
			return err
		}
		codeOf().written[name] = data
		return nil
	})
	step(sc, `^the model made the document "([^"]+)" with the heading "([^"]*)"$`, func(ctx context.Context, name, heading string) error {
		world, code := current(), codeOf()
		data, err := wordDocument(heading)
		if err != nil {
			return err
		}
		code.written[name] = data
		if err := code.ran(ctx, world, "write_document()", "", name); err != nil {
			return err
		}
		if err := code.createArtifact(ctx, world, name, name); err != nil {
			return err
		}
		if _, err := world.succeeded(); err != nil {
			return err
		}
		made, err = world.recordOf(ctx, name)
		if err != nil {
			return fmt.Errorf("the record of %s: %w", name, err)
		}
		return nil
	})
	step(sc, `^the user edited "([^"]+)" in the artifacts folder into the document with the heading "([^"]*)"$`, func(name, heading string) error {
		data, err := wordDocument(heading)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(current().artifacts, name), data, 0o600)
	})

	// The outcome.
	step(sc, `^the code was last given "([^"]+)" under /in, the document with the heading "([^"]*)"$`, func(name, heading string) error {
		runs := codeOf().engine.Runs()
		if len(runs) == 0 {
			return errors.New("the code engine was given no run")
		}
		data, ok := codeInputs(runs[len(runs)-1])[name]
		if !ok {
			return fmt.Errorf("the last run was given no %s under /in", name)
		}
		return isDocument(data, heading)
	})
	step(sc, `^the artifacts folder holds "([^"]+)", the document with the heading "([^"]*)", as the code wrote it$`, func(name, heading string) error {
		data, err := os.ReadFile(filepath.Join(current().artifacts, name))
		if err != nil {
			return err
		}
		return isDocument(data, heading)
	})
	step(sc, `^Kleia keeps a record of "([^"]+)" of kind "([^"]+)", from the conversation "([^"]+)", with the hash of the document with the heading "([^"]*)", (contaminated|not contaminated)$`,
		func(ctx context.Context, name, kind, conversation, heading, contamination string) error {
			world := current()
			if _, err := world.succeeded(); err != nil {
				return err
			}
			hash, err := documentHash(heading)
			if err != nil {
				return err
			}
			record, err := world.recordOf(ctx, name)
			if err != nil {
				return err
			}
			if record.ID == "" || record.Path != filepath.Join(world.artifacts, name) || string(record.Kind) != kind ||
				string(record.Conversation) != conversation || record.Hash != hash ||
				record.Contaminated != (contamination == "contaminated") {
				return fmt.Errorf("record %+v, want the hash %s", record, hash)
			}
			return nil
		})
	step(sc, `^the card of the call names "([^"]+)" of kind "([^"]+)" and the size of the document with the heading "([^"]*)", with the id of its record$`,
		func(ctx context.Context, name, kind, heading string) error {
			world := current()
			card, err := world.card()
			if err != nil {
				return err
			}
			data, err := wordDocument(heading)
			if err != nil {
				return err
			}
			record, err := world.recordOf(ctx, name)
			if err != nil {
				return err
			}
			if card.Name != name || card.Kind != kind || card.Size != int64(len(data)) ||
				card.Path != filepath.Join(world.artifacts, name) || card.ID != record.ID {
				return fmt.Errorf("card %+v, want %s of kind %s and %d bytes, with the record %s", card, name, kind, len(data), record.ID)
			}
			return nil
		})
	step(sc, `^the user can open "([^"]+)" from its card, but not view it in Kleia$`, func(name string) error {
		world := current()
		service := wails.NewArtifactService(wails.ArtifactDeps{
			Settings:  func() ports.Settings { return world.settings },
			Protected: world.app.Protected(),
		})
		path := filepath.Join(world.artifacts, name)
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("there is no file to open: %w", err)
		}
		token, err := service.ViewToken(path)
		if err == nil {
			return fmt.Errorf("the viewer was given the token %q for %s", token, name)
		}
		if refusal, ok := errcode.As(err); !ok || refusal.Code != errcode.ArtifactUnsupportedKind {
			return fmt.Errorf("the viewer was refused %s with %w, want %s", name, err, errcode.ArtifactUnsupportedKind)
		}
		return nil
	})
	step(sc, `^the (?:document|presentation) is changed without asking the user$`, func() error {
		world := current()
		if _, err := world.succeeded(); err != nil {
			return err
		}
		if requests := world.approver.Requests(); len(requests) > 0 {
			return fmt.Errorf("the user was asked to confirm %s", requests[0].Tool)
		}
		return nil
	})
	step(sc, `^the record of "([^"]+)" is still the one it was made with, now with the hash of the document with the heading "([^"]*)"$`,
		func(ctx context.Context, name, heading string) error {
			world := current()
			card, err := world.card()
			if err != nil {
				return err
			}
			hash, err := documentHash(heading)
			if err != nil {
				return err
			}
			record, err := world.recordOf(ctx, name)
			if err != nil {
				return err
			}
			if made.ID == "" || record.ID != made.ID || record.Kind != ports.ArtifactDocument || record.Hash != hash ||
				!record.CreatedAt.Equal(made.CreatedAt) {
				return fmt.Errorf("record %+v, made as %+v, want the hash %s", record, made, hash)
			}
			if !card.Changed || card.ID != made.ID {
				return fmt.Errorf("card %+v, want %s changed, with the record %s", card, name, made.ID)
			}
			return nil
		})
}
