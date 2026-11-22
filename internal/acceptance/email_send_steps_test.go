package acceptance_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/email"
	smtpadapter "github.com/easycraft/kleia/internal/modules/email/smtp"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the email sending tool (E10-3): email.send, called by the agent
// loop, on the world of the read tools (email_tools_steps_test.go).
//
// The tool sends through the real SMTP adapter, against one in-memory SMTP
// server (go-smtp) over loopback implicit TLS, with the certificate of the
// fake IMAP server: no network, no real mail account. The server checks the
// account's credentials (AUTH PLAIN) and records every message it accepts —
// envelope sender, recipients and raw data — so the scenarios check what
// actually left, and when.

// unusedSMTPPort is the SMTP port of an account the scenario sends nothing
// from: it is never contacted.
const unusedSMTPPort = 465

func initEmailSend(sc *godog.ScenarioContext, world func() *emailToolsWorld) {
	// The account's sending side.
	sc.Step(`^the account "([^"]+)" sends as "([^"]+)" through an SMTP server over TLS$`, func(id, address string) error {
		return world().sendsAs(id, address)
	})
	sc.Step(`^the email sender's clock reads (\S+)$`, func(at string) error {
		t, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("clock %q: %w", at, err)
		}
		world().clock = t
		return nil
	})
	sc.Step(`^the SMTP server refuses the recipient "([^"]+)"$`, func(address string) error {
		w := world()
		if w.smtp == nil {
			return errors.New("no SMTP server: configure an account that sends first")
		}
		w.smtp.refuse(address)
		return nil
	})

	// What the user answers.
	sc.Step(`^the user refuses the email$`, func() {
		world().decision = ports.Decision{Verdict: ports.VerdictRejected}
	})
	sc.Step(`^the user approves every email for the session$`, func() {
		world().decision = ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeSession}
	})

	// Outcomes of the call.
	sc.Step(`^the call to "([^"]+)" is refused by the user$`, func(tool string) error {
		return world().expectStatus(tool, command.StatusRejected)
	})
	sc.Step(`^the call to "([^"]+)" fails because a recipient was refused$`, func(tool string) error {
		w := world()
		if err := w.expectStatus(tool, command.StatusFailed); err != nil {
			return err
		}
		content, err := w.result(tool)
		if err != nil {
			return err
		}
		if !strings.Contains(content, email.ErrSendRefused.Error()) {
			return fmt.Errorf("the model is told %q, expected it to say %q", content, email.ErrSendRefused.Error())
		}
		return nil
	})
	sc.Step(`^the model is told the email was sent to (\d+) recipients, with the Message-ID of the sent message$`, func(n int) error {
		return world().expectSentResult(n)
	})
	sc.Step(`^the journal records "([^"]+)" as "([^"]+)" with the outcome "([^"]+)"$`, func(tool, decision, outcome string) error {
		return world().expectJournal(tool, ports.DecisionKind(decision), ports.Outcome(outcome))
	})

	// Approvals.
	sc.Step(`^nothing had reached the SMTP server when the approval was asked$`, func() error {
		w := world()
		if len(w.atAsk) == 0 {
			return errors.New("no approval was asked")
		}
		if w.atAsk[0] != 0 {
			return fmt.Errorf("the SMTP server held %d message(s) when the approval was asked", w.atAsk[0])
		}
		return nil
	})
	sc.Step(`^the approval was asked because the conversation holds external content$`, func() error {
		reqs := world().approver.Requests()
		if len(reqs) != 1 {
			return fmt.Errorf("%d approvals asked, expected 1", len(reqs))
		}
		if reqs[0].Reason != ports.ReasonContaminated {
			return fmt.Errorf("the approval was asked for the reason %q, expected %q", reqs[0].Reason, ports.ReasonContaminated)
		}
		return nil
	})
	sc.Step(`^the approval for "([^"]+)" shows the account "([^"]+)"$`, func(tool, id string) error {
		reqs := world().requestsFor(tool)
		if len(reqs) != 1 {
			return fmt.Errorf("%d approvals asked for %s, expected 1", len(reqs), tool)
		}
		var args struct {
			Account string `json:"account"`
		}
		if err := json.Unmarshal(reqs[0].Args, &args); err != nil {
			return fmt.Errorf("the approval shows the arguments %s: %w", reqs[0].Args, err)
		}
		return sameText("account shown in the approval", args.Account, id)
	})
	sc.Step(`^(\d+) approvals were asked for "([^"]+)"$`, func(n int, tool string) error {
		if got := len(world().requestsFor(tool)); got != n {
			return fmt.Errorf("%d approvals asked for %s, expected %d", got, tool, n)
		}
		return nil
	})
	sc.Step(`^every approval for "([^"]+)" offered only the scope "([^"]+)"$`, func(tool, scope string) error {
		reqs := world().requestsFor(tool)
		if len(reqs) == 0 {
			return fmt.Errorf("no approval asked for %s", tool)
		}
		for i, r := range reqs {
			if !slices.Equal(r.Scopes, []ports.Scope{ports.Scope(scope)}) {
				return fmt.Errorf("approval %d for %s offered the scopes %q, expected only %q", i+1, tool, r.Scopes, scope)
			}
		}
		return nil
	})

	// The server.
	sc.Step(`^the SMTP server received nothing$`, func() error {
		return world().expectDelivered(0)
	})
	sc.Step(`^the SMTP server received (\d+) messages?$`, func(n int) error {
		return world().expectDelivered(n)
	})
	sc.Step(`^the SMTP server received one message, sent by "([^"]+)" to (.+)$`, func(from, to string) error {
		return world().expectEnvelope(from, quotedList(to))
	})
	sc.Step(`^the sent message has the headers:$`, func(table *godog.Table) error {
		return world().expectHeaders(table)
	})
	sc.Step(`^the sent message has no "([^"]+)" header$`, func(name string) error {
		msg, err := world().sentMessage()
		if err != nil {
			return err
		}
		if msg.Header.Has(name) {
			return fmt.Errorf("the sent message has the header %s: %q", name, msg.Header.Get(name))
		}
		return nil
	})
	sc.Step(`^the sent message is dated (\S+)$`, func(at string) error {
		msg, err := world().sentMessage()
		if err != nil {
			return err
		}
		date, err := msg.Header.Date()
		if err != nil {
			return fmt.Errorf("the Date header %q: %w", msg.Header.Get("Date"), err)
		}
		return sameDate(date, at)
	})
	sc.Step(`^the sent message is plain text in UTF-8, reading:$`, func(text *godog.DocString) error {
		return world().expectText(text.Content)
	})
}

// The account's sending side.

// sendsAs gives the account its sender address and points it at the fake
// SMTP server, which accepts the account's username and password.
func (w *emailToolsWorld) sendsAs(id, address string) error {
	if w.smtp == nil {
		s, err := startSMTPServer()
		if err != nil {
			return err
		}
		w.smtp = s
	}
	for _, a := range w.accounts {
		if a.id == id {
			a.address = address
			a.smtpPort = w.smtp.port
			w.smtp.addUser(a.username, emailPassword)
			return nil
		}
	}
	return fmt.Errorf("no email account %q configured", id)
}

// openSender is the sender opener of the imap_smtp kind: the real SMTP
// adapter, trusting the fake server's certificate, on the scenario's clock.
func (w *emailToolsWorld) openSender(acc email.Account) (email.Sender, error) {
	tc, err := testCertificate()
	if err != nil {
		return nil, err
	}
	now := w.clock
	if now.IsZero() {
		now = referenceDate
	}
	s, err := smtpadapter.New(acc, w.secrets,
		smtpadapter.WithRootCAs(tc.cert.Leaf),
		smtpadapter.WithClock(func() time.Time { return now }),
	)
	if err != nil {
		return nil, fmt.Errorf("new SMTP sender: %w", err)
	}
	return s, nil
}

// decide is the user's answer to every approval. It first notes what the
// SMTP server held at that moment: nothing may have left before the answer.
// A user who approves the proposal unchanged sends it back as edited
// arguments, re-encoded (E10-5).
func (w *emailToolsWorld) decide(_ context.Context, req ports.ApprovalRequest) (ports.Decision, error) {
	w.atAsk = append(w.atAsk, len(w.smtp.messages()))
	d := w.decision
	if w.unchanged {
		edited, err := reencoded(req.Args)
		if err != nil {
			return ports.Decision{}, err
		}
		d.EditedArgs = edited
	}
	return d, nil
}

func (w *emailToolsWorld) requestsFor(tool string) []ports.ApprovalRequest {
	var out []ports.ApprovalRequest
	for _, r := range w.approver.Requests() {
		if r.Tool == tool {
			out = append(out, r)
		}
	}
	return out
}

var quotedRe = regexp.MustCompile(`"([^"]+)"`)

// quotedList reads `"a", "b" and "c"` as its quoted items.
func quotedList(s string) []string {
	var out []string
	for _, m := range quotedRe.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

// Checks.

func (w *emailToolsWorld) expectDelivered(n int) error {
	if err := w.exchanged(); err != nil {
		return err
	}
	if got := len(w.smtp.messages()); got != n {
		return fmt.Errorf("the SMTP server received %d message(s), expected %d", got, n)
	}
	return nil
}

func (w *emailToolsWorld) delivered() (smtpDelivery, error) {
	if err := w.expectDelivered(1); err != nil {
		return smtpDelivery{}, err
	}
	return w.smtp.messages()[0], nil
}

// expectEnvelope checks MAIL FROM and the RCPT TO set the server received.
func (w *emailToolsWorld) expectEnvelope(from string, to []string) error {
	d, err := w.delivered()
	if err != nil {
		return err
	}
	got := slices.Sorted(slices.Values(d.rcpt))
	want := slices.Sorted(slices.Values(to))
	if !slices.Equal(got, want) {
		return fmt.Errorf("the SMTP server received the recipients %q, expected %q", d.rcpt, to)
	}
	return sameText("envelope sender", d.from, from)
}

// sentMessage parses the message the server received.
func (w *emailToolsWorld) sentMessage() (*mail.Reader, error) {
	d, err := w.delivered()
	if err != nil {
		return nil, err
	}
	r, err := mail.CreateReader(bytes.NewReader(d.data))
	if err != nil {
		return nil, fmt.Errorf("the sent message is not a message: %w", err)
	}
	return r, nil
}

func (w *emailToolsWorld) expectHeaders(table *godog.Table) error {
	msg, err := w.sentMessage()
	if err != nil {
		return err
	}
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range rows {
		name, want := r["header"], r["value"]
		var got string
		switch name {
		case "From", "To", "Cc":
			list, err := msg.Header.AddressList(name)
			if err != nil {
				errs = append(errs, fmt.Errorf("the %s header %q: %w", name, msg.Header.Get(name), err))
				continue
			}
			var addrs []string
			for _, a := range list {
				addrs = append(addrs, formatAddress(email.Address{Name: a.Name, Email: a.Address}))
			}
			got = strings.Join(addrs, ", ")
		case "Subject":
			if got, err = msg.Header.Subject(); err != nil {
				errs = append(errs, fmt.Errorf("the Subject header %q: %w", msg.Header.Get(name), err))
				continue
			}
		default:
			got = msg.Header.Get(name)
		}
		errs = append(errs, sameText(name+" header", got, want))
	}
	return errors.Join(errs...)
}

// expectText checks the message is one text/plain part in UTF-8 whose
// decoded text is the given one.
func (w *emailToolsWorld) expectText(want string) error {
	msg, err := w.sentMessage()
	if err != nil {
		return err
	}
	mediaType, params, err := msg.Header.ContentType()
	if err != nil {
		return fmt.Errorf("the Content-Type header %q: %w", msg.Header.Get("Content-Type"), err)
	}
	if mediaType != "text/plain" || !strings.EqualFold(params["charset"], "utf-8") {
		return fmt.Errorf("the sent message is %q, expected text/plain; charset=utf-8", msg.Header.Get("Content-Type"))
	}
	part, err := msg.NextPart()
	if err != nil {
		return fmt.Errorf("the sent message has no text: %w", err)
	}
	body, err := io.ReadAll(part.Body)
	if err != nil {
		return fmt.Errorf("the sent message's text: %w", err)
	}
	text := strings.TrimRight(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
	return sameText("text", text, want)
}

// expectSentResult checks what the model is told of a sent email: sent, the
// number of recipients, and the Message-ID the server received.
func (w *emailToolsWorld) expectSentResult(n int) error {
	content, err := w.result(email.ToolSend)
	if err != nil {
		return err
	}
	var res struct {
		Sent       bool   `json:"sent"`
		Recipients int    `json:"recipients"`
		MessageID  string `json:"messageId"`
	}
	if err := json.Unmarshal([]byte(content), &res); err != nil {
		return fmt.Errorf("the model is told %q, not a sending result: %w", content, err)
	}
	msg, err := w.sentMessage()
	if err != nil {
		return err
	}
	if !res.Sent || res.Recipients != n {
		return fmt.Errorf("the model is told %q, expected sent to %d recipients", content, n)
	}
	header := strings.TrimSpace(msg.Header.Get("Message-Id"))
	if header == "" {
		return errors.New("the sent message has no Message-ID")
	}
	return sameText("message id told to the model", res.MessageID, header)
}

func (w *emailToolsWorld) expectJournal(tool string, decision ports.DecisionKind, outcome ports.Outcome) error {
	if err := w.exchanged(); err != nil {
		return err
	}
	var found []ports.JournalEntry
	for _, e := range w.journal.Entries() {
		if e.Tool == tool {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		return fmt.Errorf("%d journal entries for %s, expected 1", len(found), tool)
	}
	if found[0].Decision != decision || found[0].Outcome != outcome {
		return fmt.Errorf("the journal records %s as %q with the outcome %q, expected %q and %q",
			tool, found[0].Decision, found[0].Outcome, decision, outcome)
	}
	return nil
}

// Fake SMTP server.

// smtpServer is an in-memory SMTP server over loopback implicit TLS. It
// accepts AUTH PLAIN for its users, refuses the recipients it is told to, and
// records every message it accepts.
type smtpServer struct {
	server *gosmtp.Server
	port   int

	mu       sync.Mutex
	users    map[string]string
	refused  map[string]bool
	received []smtpDelivery
	authed   []string // the users that authenticated, in order (E10-6)
	mailFrom int      // MAIL FROM commands received, accepted or not (E10-6)
	// stall, when set, holds every reply to DATA until the server closes:
	// the outcome of the send is unknown to the client (E10-11).
	stall chan struct{}
}

// smtpDelivery is one accepted message: envelope and raw data.
type smtpDelivery struct {
	from string
	rcpt []string
	data []byte
}

func startSMTPServer() (*smtpServer, error) {
	tc, err := testCertificate()
	if err != nil {
		return nil, err
	}
	s := &smtpServer{users: map[string]string{}, refused: map[string]bool{}}
	s.server = gosmtp.NewServer(gosmtp.BackendFunc(func(*gosmtp.Conn) (gosmtp.Session, error) {
		return &smtpSession{srv: s}, nil
	}))
	s.server.Domain = "127.0.0.1"
	s.server.ReadTimeout = agentToolTimeout
	s.server.WriteTimeout = agentToolTimeout
	s.server.ErrorLog = log.New(discard{}, "", 0)

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return nil, fmt.Errorf("listener address %v", ln.Addr())
	}
	s.port = addr.Port
	ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{tc.cert}, MinVersion: tls.VersionTLS12})
	go func() { _ = s.server.Serve(ln) }()
	return s, nil
}

func (s *smtpServer) close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.stall != nil {
		close(s.stall)
		s.stall = nil
	}
	s.mu.Unlock()
	if err := s.server.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		return fmt.Errorf("close the fake SMTP server: %w", err)
	}
	return nil
}

func (s *smtpServer) addUser(username, password string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[username] = password
}

// stallReplies makes the server keep every message it receives without ever
// confirming it.
func (s *smtpServer) stallReplies() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stall = make(chan struct{})
}

func (s *smtpServer) refuse(address string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refused[address] = true
}

// messages returns what the server accepted; none when no server runs.
func (s *smtpServer) messages() []smtpDelivery {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.received)
}

type smtpSession struct {
	srv  *smtpServer
	user string
	from string
	rcpt []string
}

func (s *smtpSession) AuthMechanisms() []string { return []string{sasl.Plain} }

func (s *smtpSession) Auth(string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, username, password string) error {
		s.srv.mu.Lock()
		want, ok := s.srv.users[username]
		s.srv.mu.Unlock()
		if !ok || want != password {
			return gosmtp.ErrAuthFailed
		}
		s.user = username
		s.srv.mu.Lock()
		s.srv.authed = append(s.srv.authed, username)
		s.srv.mu.Unlock()
		return nil
	}), nil
}

func (s *smtpSession) Mail(from string, _ *gosmtp.MailOptions) error {
	s.srv.mu.Lock()
	s.srv.mailFrom++
	s.srv.mu.Unlock()
	if s.user == "" {
		return gosmtp.ErrAuthRequired
	}
	s.from = from
	return nil
}

func (s *smtpSession) Rcpt(to string, _ *gosmtp.RcptOptions) error {
	s.srv.mu.Lock()
	refused := s.srv.refused[to]
	s.srv.mu.Unlock()
	if refused {
		return &gosmtp.SMTPError{Code: 550, EnhancedCode: gosmtp.EnhancedCode{5, 1, 1}, Message: "No such recipient"}
	}
	s.rcpt = append(s.rcpt, to)
	return nil
}

func (s *smtpSession) Data(r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("read the message: %w", err)
	}
	s.srv.mu.Lock()
	stall := s.srv.stall
	s.srv.mu.Unlock()
	if stall != nil {
		<-stall
		return errors.New("the server closed before confirming the message")
	}
	s.srv.mu.Lock()
	defer s.srv.mu.Unlock()
	s.srv.received = append(s.srv.received, smtpDelivery{from: s.from, rcpt: slices.Clone(s.rcpt), data: data})
	return nil
}

func (s *smtpSession) Reset() {
	s.from, s.rcpt = "", nil
}

func (s *smtpSession) Logout() error { return nil }
