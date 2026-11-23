package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/modules/email"
)

// Steps of the email panel (E10-4): the inbox and the reading view, as the
// interface calls them through the Wails EmailService — outside the security
// core, so no model, no policy and no journal.
//
// The service is assembled as cmd/assistant assembles it, on the world of
// the read tools (email_tools_steps_test.go): the accounts from in-memory
// settings, opened with the real IMAP adapter against the fake IMAP server
// over loopback TLS. What the service returns is checked as the JSON that
// crosses the Wails boundary: that JSON is the frontend's contract.

// inboxPanelLimit is how many messages the panel asks for, in total after
// the merge (E10-4, P6).
const inboxPanelLimit = 50

// emailPanel is the panel's backend: the bound methods of
// wails.EmailService, their results seen as values to send as JSON.
type emailPanel struct {
	list func(ctx context.Context, limit int) (any, error)
	get  func(ctx context.Context, id string) (any, error)
}

// newEmailPanel wires the panel as cmd/assistant does.
func newEmailPanel(deps email.Deps) (emailPanel, error) {
	s := wails.NewEmailService(email.NewInbox(deps))
	return emailPanel{
		list: func(ctx context.Context, limit int) (any, error) { return s.List(ctx, limit) },
		get:  func(ctx context.Context, id string) (any, error) { return s.Get(ctx, id) },
	}, nil
}

// The JSON of the service, as the frontend reads it.

type panelAddress struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type panelError struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params"`
}

type panelItem struct {
	ID             string       `json:"id"`
	Account        string       `json:"account"`
	From           panelAddress `json:"from"`
	Subject        string       `json:"subject"`
	Date           string       `json:"date"`
	Seen           bool         `json:"seen"`
	HasAttachments bool         `json:"hasAttachments"`
}

type panelPage struct {
	Messages []panelItem `json:"messages"`
	Errors   []struct {
		Account string     `json:"account"`
		Error   panelError `json:"error"`
	} `json:"errors"`
}

type panelMessage struct {
	ID          string         `json:"id"`
	Account     string         `json:"account"`
	From        panelAddress   `json:"from"`
	To          []panelAddress `json:"to"`
	Cc          []panelAddress `json:"cc"`
	Subject     string         `json:"subject"`
	Date        string         `json:"date"`
	Text        string         `json:"text"`
	HTML        string         `json:"html"`
	Truncated   bool           `json:"truncated"`
	Attachments []struct {
		Name        string `json:"name"`
		ContentType string `json:"contentType"`
		Size        int64  `json:"size"`
	} `json:"attachments"`
}

type emailPanelWorld struct {
	tools   func() *emailToolsWorld
	html    string // the HTML body the scenario's message was sent with
	page    *panelPage
	message *panelMessage
	err     error // what the service refused with
}

func initEmailPanel(sc *godog.ScenarioContext, tools func() *emailToolsWorld) {
	var p *emailPanelWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		p = &emailPanelWorld{tools: tools}
		tools().panel = p
		return ctx, nil
	})

	// Mailbox content.
	step(sc, `^the email account "([^"]+)" for "([^"]+)" holds the unread message "([^"]+)" from "([^"]+)" to "([^"]+)", dated (\S+), with "([^"]+)" attached and the HTML body:$`,
		func(id, username, subject, from, to, date, attachment string, body *godog.DocString) error {
			at, err := time.Parse(time.RFC3339, date)
			if err != nil {
				return fmt.Errorf("date %q: %w", date, err)
			}
			acc, err := tools().addAccount(id, username)
			if err != nil {
				return err
			}
			p.html = body.Content
			acc.unseen++
			return appendTo(acc.user, rawHTMLMessage(from, to, subject, at, body.Content, attachment), false, at)
		})

	// What the user does.
	step(sc, `^the user (?:opens|has opened) the email panel$`, func(ctx context.Context) error {
		return p.open(ctx)
	})
	step(sc, `^the user opens the message "([^"]+)"$`, func(ctx context.Context, subject string) error {
		id, err := p.listedID(subject)
		if err != nil {
			return err
		}
		return p.read(ctx, id)
	})
	step(sc, `^the user opens the message with the id "([^"]+)"$`, func(ctx context.Context, id string) error {
		return p.read(ctx, id)
	})

	// What the panel receives.
	step(sc, `^the panel lists, in order:$`, func(table *godog.Table) error {
		page, err := p.listed()
		if err != nil {
			return err
		}
		return expectPanelItems(page.Messages, table)
	})
	step(sc, `^every message listed has an id that starts with its account and ":"$`, func() error {
		page, err := p.listed()
		if err != nil {
			return err
		}
		for _, m := range page.Messages {
			if !strings.HasPrefix(m.ID, m.Account+":") || len(m.ID) == len(m.Account)+1 {
				return fmt.Errorf("the message %q has the id %q, expected %q followed by its id", m.Subject, m.ID, m.Account+":")
			}
		}
		return nil
	})
	step(sc, `^the panel reports no account error$`, func() error {
		page, err := p.listed()
		if err != nil {
			return err
		}
		if len(page.Errors) != 0 {
			return fmt.Errorf("account errors %+v", page.Errors)
		}
		return nil
	})
	step(sc, `^the panel reports the account "([^"]+)" failing with the code "([^"]+)"$`, func(id, code string) error {
		page, err := p.listed()
		if err != nil {
			return err
		}
		for _, e := range page.Errors {
			if e.Account == id {
				return errors.Join(
					sameValue("code of "+id, e.Error.Code, code),
					sameValue("account named by the code", e.Error.Params["account"], id),
				)
			}
		}
		return fmt.Errorf("no error for the account %q in %+v", id, page.Errors)
	})
	step(sc, `^the panel shows the message:$`, func(table *godog.Table) error {
		m, err := p.opened()
		if err != nil {
			return err
		}
		return expectPanelMessage(m, table)
	})
	step(sc, `^the panel receives the HTML body exactly as sent$`, func() error {
		m, err := p.opened()
		if err != nil {
			return err
		}
		if strings.TrimSpace(m.HTML) != strings.TrimSpace(p.html) {
			return fmt.Errorf("the panel receives the HTML %q, expected it as sent: %q", m.HTML, p.html)
		}
		return nil
	})
	step(sc, `^the panel is refused with the code "([^"]+)"$`, func(code string) error {
		got, err := p.refused()
		if err != nil {
			return err
		}
		return sameValue("code", got.Code, code)
	})
	step(sc, `^the panel is refused with the code "([^"]+)" naming the account "([^"]+)"$`, func(code, id string) error {
		got, err := p.refused()
		if err != nil {
			return err
		}
		return errors.Join(
			sameValue("code", got.Code, code),
			sameValue("account named by the code", got.Params["account"], id),
		)
	})
}

// service assembles the panel's backend on the scenario's settings.
func (p *emailPanelWorld) service() (emailPanel, error) {
	w := p.tools()
	deps, err := w.withGmailAccounts(email.Deps{
		Settings: w.settings,
		Open:     map[string]func(email.Account) (email.Mailbox, error){emailAccountKind: w.open},
	})
	if err != nil {
		return emailPanel{}, err
	}
	if deps, err = w.withOutlookAccounts(deps); err != nil {
		return emailPanel{}, err
	}
	if deps, err = w.withMailAppAccounts(deps); err != nil {
		return emailPanel{}, err
	}
	return newEmailPanel(deps)
}

func (p *emailPanelWorld) open(ctx context.Context) error {
	s, err := p.service()
	if err != nil {
		return err
	}
	// A refusal is an outcome the scenario checks, not a failed step.
	var out any
	out, p.err = s.list(ctx, inboxPanelLimit)
	if p.err == nil {
		var page panelPage
		if err := throughJSON(out, &page); err != nil {
			return err
		}
		p.page = &page
	}
	return nil
}

func (p *emailPanelWorld) read(ctx context.Context, id string) error {
	s, err := p.service()
	if err != nil {
		return err
	}
	var out any
	out, p.err = s.get(ctx, id)
	if p.err == nil {
		var m panelMessage
		if err := throughJSON(out, &m); err != nil {
			return err
		}
		p.message = &m
	}
	return nil
}

// throughJSON sends a value through JSON, as Wails does.
func throughJSON(v, into any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("the service returned a value that is not JSON: %w", err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("the service returned %s: %w", raw, err)
	}
	return nil
}

func (p *emailPanelWorld) listedID(subject string) (string, error) {
	page, err := p.listed()
	if err != nil {
		return "", err
	}
	for _, m := range page.Messages {
		if m.Subject == subject {
			return m.ID, nil
		}
	}
	return "", fmt.Errorf("the panel lists no %q to open: %+v", subject, page.Messages)
}

func (p *emailPanelWorld) listed() (panelPage, error) {
	if p.err != nil {
		return panelPage{}, fmt.Errorf("the panel was refused: %s", wails.MarshalError(p.err))
	}
	if p.page == nil {
		return panelPage{}, errors.New("the user did not open the email panel")
	}
	return *p.page, nil
}

func (p *emailPanelWorld) opened() (panelMessage, error) {
	if p.err != nil {
		return panelMessage{}, fmt.Errorf("the panel was refused: %s", wails.MarshalError(p.err))
	}
	if p.message == nil {
		return panelMessage{}, errors.New("the user opened no message")
	}
	return *p.message, nil
}

// refused is the error as the frontend receives it: the payload Wails sends.
func (p *emailPanelWorld) refused() (panelError, error) {
	if p.err == nil {
		return panelError{}, errors.New("the panel was not refused")
	}
	var got panelError
	if err := json.Unmarshal(wails.MarshalError(p.err), &got); err != nil {
		return panelError{}, fmt.Errorf("error payload: %w", err)
	}
	return got, nil
}

func renderPanelAddress(a panelAddress) string {
	return formatAddress(email.Address{Name: a.Name, Email: a.Email})
}

func expectPanelItems(got []panelItem, table *godog.Table) error {
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	if len(got) != len(rows) {
		return fmt.Errorf("%d messages listed, expected %d: %+v", len(got), len(rows), got)
	}
	for i, r := range rows {
		m := got[i]
		row := fmt.Sprintf("row %d", i+1)
		date, err := time.Parse(time.RFC3339, m.Date)
		if err != nil {
			return fmt.Errorf("%s: date %q: %w", row, m.Date, err)
		}
		if err := errors.Join(
			sameValue(row+" account", m.Account, r["account"]),
			sameValue(row+" from", renderPanelAddress(m.From), r["from"]),
			sameValue(row+" subject", m.Subject, r["subject"]),
			sameDate(date, r["date"]),
			sameValue(row+" seen", yesNo(m.Seen), r["seen"]),
		); err != nil {
			return err
		}
	}
	return nil
}

// expectPanelMessage checks a message against a two-column table.
func expectPanelMessage(m panelMessage, table *godog.Table) error {
	want := make(map[string]string, len(table.Rows))
	for _, row := range table.Rows {
		if len(row.Cells) != 2 {
			return errors.New("the message table has two columns: field and value")
		}
		want[row.Cells[0].Value] = row.Cells[1].Value
	}
	to := make([]string, len(m.To))
	for i, a := range m.To {
		to[i] = renderPanelAddress(a)
	}
	attachments := make([]string, len(m.Attachments))
	for i, a := range m.Attachments {
		attachments[i] = fmt.Sprintf("%s (%s)", a.Name, a.ContentType)
	}
	date, err := time.Parse(time.RFC3339, m.Date)
	if err != nil {
		return fmt.Errorf("date %q: %w", m.Date, err)
	}
	return errors.Join(
		sameValue("account", m.Account, want["account"]),
		sameValue("from", renderPanelAddress(m.From), want["from"]),
		sameValue("to", strings.Join(to, ", "), want["to"]),
		sameValue("subject", m.Subject, want["subject"]),
		sameDate(date, want["date"]),
		sameValue("attachments", strings.Join(attachments, ", "), want["attachments"]),
	)
}

// rawHTMLMessage is an HTML message with a small PDF attached.
func rawHTMLMessage(from, to, subject string, date time.Time, html, attachment string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\nTo: %s\nSubject: %s\nDate: %s\nMIME-Version: 1.0\n", from, to, subject, date.Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=\"part\"\n\n"+
		"--part\nContent-Type: text/html; charset=utf-8\n\n%s\n"+
		"--part\nContent-Type: application/pdf; name=%q\n"+
		"Content-Disposition: attachment; filename=%q\n"+
		"Content-Transfer-Encoding: base64\n\nJVBERi0xLjQK\n--part--\n", html, attachment, attachment)
	return []byte(b.String())
}
