package acceptance_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"
)

// Steps of the attachments sent from Outlook, Apple Mail and classic
// Outlook accounts (E46-2), on the world of the email tools
// (email_tools_steps_test.go) and the allowed folder of the E46-1 steps
// (email_send_attachments_steps_test.go).
//
// Outlook is the Microsoft fake: what sendMail was given is what the
// steps read. The mail apps are the fake of mailapp_fake_test.go: the
// bridge reads the files the send script is given when it runs
// (appleMailFake.Attach), as the app would. The application's outgoing
// folder is a folder of the scenario's temporary root
// (email_send_attachments_apps_seam_test.go): the steps look at it on
// disk.

// sendFolderPrefix starts the name of every send folder of the outgoing
// folder.
const sendFolderPrefix = "send-"

func initEmailSendAttachmentsApps(sc *godog.ScenarioContext, world func() *emailToolsWorld) {
	// The outgoing folder.
	step(sc, `^the application's outgoing folder holds the send folder "([^"]+)", last changed (\S+)$`, func(name, when string) error {
		at, err := time.Parse(time.RFC3339, when)
		if err != nil {
			return fmt.Errorf("date %q: %w", when, err)
		}
		return world().leaveSendFolder(name, at)
	})

	// Outlook.
	step(sc, `^Microsoft Graph was given nothing to send$`, func() error {
		if sent := world().microsoft().snapshot().sent; len(sent) != 0 {
			return fmt.Errorf("Microsoft Graph was given %d message(s) to send, expected none", len(sent))
		}
		return nil
	})

	// The mail apps.
	step(sc, `^(Apple Mail|classic Outlook) was given one attachment: a copy of "([^"]+)" under that name, in a send folder of the application's outgoing folder, holding the file's bytes$`,
		func(app, name string) error {
			return world().expectStagedCopy(app, name)
		})
	step(sc, `^the copy given to (Apple Mail|classic Outlook) was readable by the user only$`, func(app string) error {
		c, err := world().givenCopy(app)
		if err != nil {
			return err
		}
		if runtime.GOOS == "windows" {
			// No Unix permissions: the folder inherits the ACL of the
			// user's own application data.
			return nil
		}
		if c.dirMode != 0o700 || c.mode != 0o600 {
			return fmt.Errorf("the copy %s was %v in a folder %v, expected -rw------- in a folder -rwx------", c.path, c.mode, c.dirMode)
		}
		return nil
	})
	step(sc, `^the copy given to Apple Mail is still there for Mail to read$`, func() error {
		w := world()
		c, err := w.givenCopy("Apple Mail")
		if err != nil {
			return err
		}
		content, err := os.ReadFile(c.path) // #nosec G304 -- the copy staged in the scenario's temporary folder
		if err != nil {
			return fmt.Errorf("the copy given to Apple Mail is no longer there for Mail to read: %w", err)
		}
		if !bytes.Equal(content, c.content) {
			return fmt.Errorf("the copy given to Apple Mail now holds %q, expected %q", content, c.content)
		}
		return nil
	})
	step(sc, `^the application's outgoing folder holds no send folder$`, func() error {
		folders, err := world().sendFolders()
		if err != nil {
			return err
		}
		if len(folders) != 0 {
			return fmt.Errorf("the application's outgoing folder still holds the send folders %q", folders)
		}
		return nil
	})
	step(sc, `^the send folder "([^"]+)" is (gone from|still in) the application's outgoing folder$`, func(name, state string) error {
		folders, err := world().sendFolders()
		if err != nil {
			return err
		}
		switch there := slices.Contains(folders, name); {
		case state == "gone from" && there:
			return fmt.Errorf("the send folder %q, older than one hour, was not swept: %q", name, folders)
		case state == "still in" && !there:
			return fmt.Errorf("the send folder %q, younger than one hour, was swept: %q", name, folders)
		}
		return nil
	})
}

// outgoing is the application's outgoing folder; empty when the scenario
// has no allowed folder, so no application's folders either.
func (w *emailToolsWorld) outgoing() string {
	if w.files == nil {
		return ""
	}
	return outgoingFolder(w.files.app)
}

// senderClock is what the email sender's clock reads.
func (w *emailToolsWorld) senderClock() time.Time {
	if w.clock.IsZero() {
		return referenceDate
	}
	return w.clock
}

// leaveSendFolder leaves in the outgoing folder a send folder of an
// earlier send, holding one copy, as that send left it, last changed at.
func (w *emailToolsWorld) leaveSendFolder(name string, at time.Time) error {
	if _, err := w.mailFolder(); err != nil {
		return err
	}
	dir := filepath.Join(w.outgoing(), name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("send folder %s: %w", name, err)
	}
	file := filepath.Join(dir, "earlier.pdf")
	if err := os.WriteFile(file, []byte("%PDF-1.4 an earlier email"), 0o600); err != nil {
		return fmt.Errorf("send folder %s: %w", name, err)
	}
	for _, p := range []string{file, dir} {
		if err := os.Chtimes(p, at, at); err != nil {
			return fmt.Errorf("send folder %s: %w", name, err)
		}
	}
	return nil
}

// sendFolders are the names of the send folders in the outgoing folder,
// none when it does not exist.
func (w *emailToolsWorld) sendFolders() ([]string, error) {
	out := w.outgoing()
	if out == "" {
		return nil, errors.New("the scenario has no application's folders")
	}
	entries, err := os.ReadDir(out)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the application's outgoing folder: %w", err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), sendFolderPrefix) {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// givenCopy is the only file the app was given to attach.
func (w *emailToolsWorld) givenCopy(app string) (attachedCopy, error) {
	m := w.mail()
	if err := m.is(app); err != nil {
		return attachedCopy{}, err
	}
	given := m.attachments()
	if len(given) != 1 {
		return attachedCopy{}, fmt.Errorf("%s was given %d file(s) to attach, expected one", app, len(given))
	}
	return given[0], nil
}

// expectStagedCopy checks the app was given, to attach, one copy of the
// file of "Documents": an absolute path, directly inside a send folder of
// the application's outgoing folder (never the user's own file), under
// the file's own name, holding the bytes the user approved when the
// script ran.
func (w *emailToolsWorld) expectStagedCopy(app, name string) error {
	c, err := w.givenCopy(app)
	if err != nil {
		return err
	}
	want, ok := w.files.written[name]
	if !ok || want == nil {
		return fmt.Errorf("the scenario wrote no file %q", name)
	}
	original := filepath.Join(w.files.docs, name)
	sendFolder := filepath.Dir(c.path)
	var errs []error
	if !filepath.IsAbs(c.path) {
		errs = append(errs, fmt.Errorf("%s was given the relative path %q", app, c.path))
	}
	if c.path == original {
		errs = append(errs, fmt.Errorf("%s was given the user's own file %s, not a copy", app, original))
	}
	if filepath.Dir(sendFolder) != w.outgoing() || !strings.HasPrefix(filepath.Base(sendFolder), sendFolderPrefix) {
		errs = append(errs, fmt.Errorf("%s was given %s, expected a file of a %s* folder of %s", app, c.path, sendFolderPrefix, w.outgoing()))
	}
	if filepath.Base(c.path) != name {
		errs = append(errs, fmt.Errorf("%s was given the copy %q, expected it named %q", app, filepath.Base(c.path), name))
	}
	if !bytes.Equal(c.content, want) {
		errs = append(errs, fmt.Errorf("%s found %q in the copy, expected the bytes of the file, %q", app, c.content, want))
	}
	return errors.Join(errs...)
}
