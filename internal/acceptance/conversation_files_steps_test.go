package acceptance_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// conversationFiles is what the interface received when it listed the files
// of a conversation (E26-7).
type conversationFiles struct {
	listed wails.ConversationFiles
	err    error
}

// initConversationFiles holds the steps of the files of a conversation
// (E26-7): the calls of the scenario make one conversation (the world's
// history), saved in a store, then listed through the Wails service.
func initConversationFiles(sc *godog.ScenarioContext, world func() *filesWorld) {
	var got *conversationFiles
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		got = &conversationFiles{}
		return ctx, nil
	})

	list := func(id string) error {
		w := world()
		ctx := context.Background()
		store, err := openStore(ctx, ":memory:")
		if err != nil {
			return err
		}
		defer func() { _ = store.Close() }()
		now := time.Now()
		conv := ports.Conversation{ID: "files", Messages: w.history, CreatedAt: now, UpdatedAt: now}
		if err := store.Save(ctx, conv); err != nil {
			return err
		}
		res, err := wails.NewFilesService(w.deps(), store).ConversationFiles(ctx, id)
		if err != nil {
			got.err = err // kept for its own step
			return nil
		}
		got.listed, err = roundTrip[wails.ConversationFiles](res)
		return err
	}
	listed := func() ([]wails.ConversationFile, error) {
		if got.err != nil {
			return nil, fmt.Errorf("the listing failed: %w", got.err)
		}
		return got.listed.Files, nil
	}

	step(sc, `^the user attached "([^"]+)" of type "([^"]+)" and (\d+) bytes$`, func(name, mediaType string, size int64) {
		w := world()
		sum := sha256.Sum256([]byte(name))
		w.history = append(w.history, ports.Message{Role: ports.RoleUser, At: time.Now(), Parts: []ports.Part{
			ports.TextPart{Text: "Here is a file"},
			ports.AttachmentPart{ID: hex.EncodeToString(sum[:]), Name: name, MediaType: mediaType, Size: size, Kind: ports.AttachmentText},
		}})
	})
	step(sc, `^the user deletes "([^"]+)" from the disk$`, func(rel string) error {
		return os.Remove(filepath.Join(world().docs, rel))
	})
	step(sc, `^the interface lists the files of the conversation$`, func() error {
		return list("files")
	})
	step(sc, `^the interface lists the files of the conversation "([^"]+)"$`, list)

	step(sc, `^the files listed are ("[^"]+"(?:, "[^"]+")*(?: and "[^"]+")?)$`, func(names string) error {
		files, err := listed()
		if err != nil {
			return err
		}
		var paths, want []string
		for _, f := range files {
			paths = append(paths, f.Path)
			if f.At == "" {
				return fmt.Errorf("%s listed without its date", f.Path)
			}
		}
		for _, rel := range quotedList(names) {
			want = append(want, filepath.Join(world().docs, rel))
		}
		if strings.Join(paths, "|") != strings.Join(want, "|") {
			return fmt.Errorf("listed %v, want %v", paths, want)
		}
		return nil
	})
	step(sc, `^"([^"]+)" is listed as (existing|missing)$`, func(rel, state string) error {
		files, err := listed()
		if err != nil {
			return err
		}
		path := filepath.Join(world().docs, rel)
		for _, f := range files {
			if f.Path == path {
				if f.Exists != (state == "existing") {
					return fmt.Errorf("%s exists: %v", rel, f.Exists)
				}
				return nil
			}
		}
		return fmt.Errorf("%s not listed in %+v", rel, files)
	})
	step(sc, `^no file is listed$`, func() error {
		files, err := listed()
		if err != nil {
			return err
		}
		if len(files) != 0 {
			return fmt.Errorf("listed %+v", files)
		}
		return nil
	})
	step(sc, `^the attachments listed are:$`, func(table *godog.Table) error {
		if got.err != nil {
			return fmt.Errorf("the listing failed: %w", got.err)
		}
		var want []string
		for _, row := range table.Rows[1:] {
			want = append(want, row.Cells[0].Value+" "+row.Cells[1].Value+" "+row.Cells[2].Value)
		}
		var have []string
		for _, a := range got.listed.Attachments {
			if a.ID == "" {
				return fmt.Errorf("%s listed without its id", a.Name)
			}
			have = append(have, a.Name+" "+a.Type+" "+strconv.FormatInt(a.Size, 10))
		}
		if strings.Join(have, "|") != strings.Join(want, "|") {
			return fmt.Errorf("listed %v, want %v", have, want)
		}
		return nil
	})
	step(sc, `^the files listing fails with the error code "([^"]+)"$`, func(code string) error {
		if got.err == nil {
			return fmt.Errorf("the listing did not fail: %+v", got.listed)
		}
		var sent wails.ErrorPayload
		if err := json.Unmarshal(wails.MarshalError(got.err), &sent); err != nil {
			return err
		}
		if string(sent.Code) != code {
			return fmt.Errorf("code %q, want %q", sent.Code, code)
		}
		return nil
	})
}
