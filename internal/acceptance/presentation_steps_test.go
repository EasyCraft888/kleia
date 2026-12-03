package acceptance_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the PowerPoint presentation artifact (F7-9, ADR 0088, "The Office
// kinds"), in the world of the files in and out of the code tool: the
// codetest engine writes under /out a deck python-pptx 1.0.2 saved, kept in
// testdata/presentations, and the model makes it an artifact or replaces one
// with it through the real security core, file system and store, where Kleia
// checks the deck before writing it.

// presentationFixtures is the folder of the decks python-pptx saved, on its
// default template: a title slide, then the slides each deck says.
var presentationFixtures = filepath.Join("testdata", "presentations")

// presentationFiles are the decks and templates of the scenarios, by what the
// scenario says of them.
var presentationFiles = map[string]string{
	// A title slide, a slide of bullets on two levels and a native chart in a
	// content placeholder, every text placeholder without autofit.
	"deck that keeps to the template's layouts": "compliant.pptx",
	// The same deck, with a fourth slide of bullets.
	"deck that keeps to the template's layouts, with a slide of next steps": "compliant-revised.pptx",
	// The same deck as the first, its title changed.
	"deck that the user retitled by hand": "hand-edited.pptx",
	// Its second slide holds the text box "TextBox 2", on no placeholder.
	"deck that adds a free text box to its second slide": "free-text-box.pptx",
	// Its second slide gives "Content Placeholder 2" a position and size of
	// its own.
	"deck that moves the content placeholder of its second slide": "moved-placeholder.pptx",
	// Its second slide lets "Content Placeholder 2" shrink its text
	// (normAutofit).
	"deck that lets its second slide shrink the text to fit": "shrunk-text.pptx",
	// Its second slide puts fifteen long bullets in "Content Placeholder 2".
	"deck that puts more text on its second slide than its layout holds": "overflowing-text.pptx",
	// python-pptx's default template, saved as a .potx.
	"template the user downloaded": "brand.potx",
}

// presentationFile is the deck or template the scenario names, as
// python-pptx saved it.
func presentationFile(described string) ([]byte, error) {
	name, ok := presentationFiles[described]
	if !ok {
		return nil, fmt.Errorf("no fixture is the %s", described)
	}
	return os.ReadFile(filepath.Join(presentationFixtures, name))
}

// isPresentation checks that data is, byte for byte, the deck described.
func isPresentation(data []byte, described string) error {
	want, err := presentationFile(described)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, want) {
		return fmt.Errorf("the file is not the %s: %d bytes, want %d", described, len(data), len(want))
	}
	return nil
}

// presentationHash is the hash of the deck described.
func presentationHash(described string) (string, error) {
	data, err := presentationFile(described)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func initPresentation(sc *godog.ScenarioContext, current func() *artifactWorld, codeOf func() *codeFiles) {
	// made is the record of the deck as the model made it, to tell it from a
	// new one.
	var made ports.Artifact
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		made = ports.Artifact{}
		return ctx, nil
	})

	// What the code saves, and what the user did.
	step(sc, `^the code saves "([^"]+)" as a (deck that .+) under /out$`, func(name, described string) error {
		data, err := presentationFile(described)
		if err != nil {
			return err
		}
		codeOf().written[name] = data
		return nil
	})
	step(sc, `^the model made the deck "([^"]+)" that (.+)$`, func(ctx context.Context, name, described string) error {
		world, code := current(), codeOf()
		data, err := presentationFile("deck that " + described)
		if err != nil {
			return err
		}
		code.written[name] = data
		if err := code.ran(ctx, world, "build_deck()", "", name); err != nil {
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
	step(sc, `^the user edited "([^"]+)" in the artifacts folder into the (deck that .+)$`, func(name, described string) error {
		data, err := presentationFile(described)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(current().artifacts, name), data, 0o600)
	})
	step(sc, `^the user keeps the template "(Downloads/[^"]+)" they downloaded, in the folder "Projects"$`, func(name string) error {
		data, err := presentationFile("template the user downloaded")
		if err != nil {
			return err
		}
		path := filepath.Join(current().projects, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(path, data, 0o600)
	})

	// The outcome.
	step(sc, `^the code was last given "([^"]+)" under /in, the ((?:deck|template) .+)$`, func(name, described string) error {
		runs := codeOf().engine.Runs()
		if len(runs) == 0 {
			return errors.New("the code engine was given no run")
		}
		data, ok := codeInputs(runs[len(runs)-1])[name]
		if !ok {
			return fmt.Errorf("the last run was given no %s under /in", name)
		}
		return isPresentation(data, described)
	})
	step(sc, `^the artifacts folder holds "([^"]+)", the (deck that .+), as the code wrote it$`, func(name, described string) error {
		data, err := os.ReadFile(filepath.Join(current().artifacts, name))
		if err != nil {
			return err
		}
		return isPresentation(data, described)
	})
	step(sc, `^Kleia keeps a record of "([^"]+)" of kind "([^"]+)", from the conversation "([^"]+)", with the hash of the (deck that .+), (contaminated|not contaminated)$`,
		func(ctx context.Context, name, kind, conversation, described, contamination string) error {
			world := current()
			if _, err := world.succeeded(); err != nil {
				return err
			}
			hash, err := presentationHash(described)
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
	step(sc, `^the card of the call names "([^"]+)" of kind "([^"]+)" and the size of the (deck that .+), with the id of its record$`,
		func(ctx context.Context, name, kind, described string) error {
			world := current()
			card, err := world.card()
			if err != nil {
				return err
			}
			data, err := presentationFile(described)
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
	step(sc, `^the record of "([^"]+)" is still the one it was made with, now with the hash of the (deck that .+)$`,
		func(ctx context.Context, name, described string) error {
			world := current()
			card, err := world.card()
			if err != nil {
				return err
			}
			hash, err := presentationHash(described)
			if err != nil {
				return err
			}
			record, err := world.recordOf(ctx, name)
			if err != nil {
				return err
			}
			if made.ID == "" || record.ID != made.ID || record.Kind != ports.ArtifactPresentation || record.Hash != hash ||
				!record.CreatedAt.Equal(made.CreatedAt) {
				return fmt.Errorf("record %+v, made as %+v, want the hash %s", record, made, hash)
			}
			if !card.Changed || card.ID != made.ID {
				return fmt.Errorf("card %+v, want %s changed, with the record %s", card, name, made.ID)
			}
			return nil
		})

	// The refusals.
	step(sc, `^the refusal names the slide (\d+) and the (shape|placeholder) "([^"]+)"$`, func(slide int, part, name string) error {
		finished, err := current().last()
		if err != nil {
			return err
		}
		if finished.Error == nil {
			return fmt.Errorf("status %s, no error: %s", finished.Status, finished.Result)
		}
		params := finished.Error.Params
		if params["slide"] != strconv.Itoa(slide) || params[part] != name {
			return fmt.Errorf("the refusal names %v, want the slide %d and the %s %q", params, slide, part, name)
		}
		return nil
	})
	step(sc, `^the refusal names the file "([^"]+)"$`, func(name string) error {
		finished, err := current().last()
		if err != nil {
			return err
		}
		if finished.Error == nil || finished.Error.Params["name"] != name {
			return fmt.Errorf("status %s, error %s, want the file %s named", finished.Status, artifactErrorText(finished), name)
		}
		return nil
	})
	step(sc, `^the model is told nothing was written, and to split the slide or use another layout$`, func() error {
		finished, err := current().last()
		if err != nil {
			return err
		}
		told := strings.ToLower(finished.Result)
		for _, want := range []string{"nothing was written", "split", "layout"} {
			if !strings.Contains(told, want) {
				return fmt.Errorf("the model read %q, without %q", finished.Result, want)
			}
		}
		return nil
	})
}
