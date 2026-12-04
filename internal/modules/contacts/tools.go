package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Names of the tools (E28-5, ADR 0081).
const (
	ToolList   = "contacts.list"
	ToolSearch = "contacts.search"
	ToolRead   = "contacts.read"
	ToolCreate = "contacts.create"
	ToolUpdate = "contacts.update"
)

// DefaultRules are the module's default permission levels: the read tools
// only look, so they need no validation of their own unless a rule of the
// user says otherwise. The writes have no rule: they are confirmed by
// default (policy.DefaultLevel).
var DefaultRules = []ports.PermissionRule{
	{Pattern: ToolList, Level: ports.LevelAuto},
	{Pattern: ToolSearch, Level: ports.LevelAuto},
	{Pattern: ToolRead, Level: ports.LevelAuto},
}

// Tools returns the tools of the module, built on one Directory: they work
// for every kind through its factories.
func Tools(d Deps) []command.Handler {
	x := NewDirectory(d)
	return []command.Handler{listTool{x}, searchTool{x}, readTool{x}, createTool{x}, updateTool{x}}
}

// readEffects: everything a contact holds is third-party content (ADR
// 0081, § What is untrusted), and reading changes nothing.
var readEffects = command.Effects{Impact: command.ReadOnly, Output: command.Untrusted, Source: ports.SourceContacts}

// Default limits of the listing tools, when the model gives none.
const (
	defaultListLimit   = 100
	defaultSearchLimit = 20
)

const accountProperty = `
    "account": {"type": "string", "pattern": "^[a-z0-9_]{1,32}$", "description": "Only this contacts account, by its id; omit for every account."},
    "group": {"type": "string", "minLength": 3, "description": "Only the contacts of this group, by its id in the groups of a contacts.list result."}`

const listSchema = `{
  "type": "object",
  "properties": {` + accountProperty + `,
    "limit": {"type": "integer", "minimum": 1, "maximum": 200, "description": "Maximum number of contacts in all (default 100)."}
  },
  "additionalProperties": false
}`

const searchSchema = `{
  "type": "object",
  "required": ["text"],
  "properties": {
    "text": {"type": "string", "minLength": 1, "maxLength": 200, "description": "Words searched in the names, the nickname, the organization and the email addresses, every word must appear, case and accents ignored; or a phone number, matched on its digits, national and international forms alike."},` + accountProperty + `,
    "limit": {"type": "integer", "minimum": 1, "maximum": 50, "description": "Maximum number of contacts in all (default 20)."}
  },
  "additionalProperties": false
}`

const readSchema = `{
  "type": "object",
  "required": ["id"],
  "properties": {
    "id": {"type": "string", "minLength": 3, "description": "The id of a contact, as contacts.list, contacts.search or contacts.create gave it."}
  },
  "additionalProperties": false
}`

const listingNote = ` The result is {"contacts": [{id, account, name, organization, jobTitle, emails, phones, groups}], ` +
	`"errors": [{account, error}], "limits": {limit, truncated}}: contacts sorted by name, "groups" the ids of their groups; ` +
	`"errors" lists the accounts that did not answer, by code; "limits" is present when more contacts matched than the limit: narrow the request. ` +
	`Read a contact's addresses, birthday and notes with contacts.read and its id. The same person in two accounts appears twice.`

// Listing tools.

type listTool struct{ x *Directory }

func (listTool) Spec() command.Spec {
	return command.Spec{
		Name: ToolList,
		Description: "List the user's contacts, of every account or of one group." + listingNote +
			` The result also has "groups": [{id, account, name}], the groups of the accounts read.`,
		InputSchema: json.RawMessage(listSchema),
		Activity:    &command.Activity{},
	}
}

func (listTool) Effects() command.Effects { return readEffects }

type listArgs struct {
	Account string `json:"account"`
	Group   string `json:"group"`
	Limit   int    `json:"limit"`
}

func (t listTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in listArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolList, command.ErrInvalidArgs)
	}
	return listing(ctx, t.x, ToolList, in, "", defaultListLimit, MaxList)
}

type searchTool struct{ x *Directory }

func (searchTool) Spec() command.Spec {
	return command.Spec{
		Name:        ToolSearch,
		Description: "Search the user's contacts by a name, an organization, an email address or a phone number." + listingNote,
		InputSchema: json.RawMessage(searchSchema),
		Activity:    &command.Activity{Object: "text"},
	}
}

func (searchTool) Effects() command.Effects { return readEffects }

func (t searchTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		listArgs
		Text string `json:"text"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolSearch, command.ErrInvalidArgs)
	}
	if strings.TrimSpace(in.Text) == "" {
		return command.Output{}, fmt.Errorf("%s: %w: text is empty", ToolSearch, command.ErrInvalidArgs)
	}
	return listing(ctx, t.x, ToolSearch, in.listArgs, in.Text, defaultSearchLimit, MaxSearch)
}

type listedJSON struct {
	ID           string   `json:"id"`
	Account      string   `json:"account"`
	Name         string   `json:"name"`
	Organization string   `json:"organization,omitempty"`
	JobTitle     string   `json:"jobTitle,omitempty"`
	Emails       []string `json:"emails"`
	Phones       []string `json:"phones"`
	Groups       []string `json:"groups"`
}

type groupJSON struct {
	ID      string `json:"id"`
	Account string `json:"account"`
	Name    string `json:"name"`
}

type accountErrorJSON struct {
	Account string `json:"account"`
	Error   string `json:"error"`
}

type limitsJSON struct {
	Limit     int  `json:"limit"`
	Truncated bool `json:"truncated"`
}

type listingJSON struct {
	Contacts []listedJSON       `json:"contacts"`
	Groups   []groupJSON        `json:"groups,omitempty"`
	Errors   []accountErrorJSON `json:"errors,omitempty"`
	Limits   *limitsJSON        `json:"limits,omitempty"`
}

// listing runs a listing tool. A named account or group that fails, or
// every account failing, fails the call.
func listing(ctx context.Context, x *Directory, tool string, in listArgs, text string, def, maxLimit int) (command.Output, error) {
	limit := in.Limit
	switch {
	case limit == 0:
		limit = def
	case limit < 0 || limit > maxLimit:
		return command.Output{}, toolError(tool, in.Account, fmt.Errorf("%w: limit %d not in 1..%d", ErrInvalidQuery, limit, maxLimit))
	}
	l, err := x.List(ctx, ListQuery{Account: in.Account, Group: in.Group, Text: text, Limit: limit, Groups: tool == ToolList})
	if err != nil {
		account := in.Account
		if account == "" && in.Group != "" {
			account, _, _, _ = ParseGroupRef(in.Group) // an invalid reference names no account
		}
		return command.Output{}, toolError(tool, account, err)
	}
	if len(l.Errors) > 0 && (in.Account != "" || in.Group != "" || l.AllFailed()) {
		e := l.Errors[0]
		return command.Output{}, toolError(tool, e.Account, e.Err)
	}
	out := listingJSON{Contacts: make([]listedJSON, 0, len(l.Contacts))}
	for _, c := range l.Contacts {
		out.Contacts = append(out.Contacts, listedOf(c))
	}
	if tool == ToolList {
		out.Groups = make([]groupJSON, 0, len(l.Groups))
		for _, g := range l.Groups {
			out.Groups = append(out.Groups, groupJSON{ID: g.Ref(), Account: g.Account, Name: g.Name})
		}
	}
	for _, e := range l.Errors {
		out.Errors = append(out.Errors, accountErrorJSON{Account: e.Account, Error: string(e.Code().Code)})
	}
	if l.Truncated {
		out.Limits = &limitsJSON{Limit: limit, Truncated: true}
	}
	return output(tool, out)
}

func listedOf(l Listed) listedJSON {
	out := listedJSON{
		ID: l.Ref(), Account: l.Account, Name: Name(l.Contact), Organization: l.Organization, JobTitle: l.JobTitle,
		Emails: make([]string, 0, len(l.Emails)), Phones: make([]string, 0, len(l.Phones)), Groups: l.GroupRefs(),
	}
	for _, e := range l.Emails {
		out.Emails = append(out.Emails, e.Address)
	}
	for _, p := range l.Phones {
		out.Phones = append(out.Phones, p.Number)
	}
	return out
}

// Reading.

type readTool struct{ x *Directory }

func (readTool) Spec() command.Spec {
	return command.Spec{
		Name: ToolRead,
		Description: "Read one of the user's contacts by the id contacts.list or contacts.search gave. " +
			`The result is {"contact": {id, account, name, displayName, givenName, familyName, nickname, organization, jobTitle, ` +
			`emails: [{address, label}], phones: [{number, label}], addresses: [{street, city, region, postalCode, country, label}], ` +
			`birthday, urls, notes, notesTruncated, groups: [{id, name}]}}: a label is home, work, mobile or other; ` +
			`a birthday is YYYY-MM-DD, or --MM-DD without a year; the notes are cut when long (notesTruncated).`,
		InputSchema: json.RawMessage(readSchema),
		Activity:    &command.Activity{},
	}
}

func (readTool) Effects() command.Effects { return readEffects }

// MaxNotesChars bounds the notes contacts.read returns.
const MaxNotesChars = 8000

type emailJSON struct {
	Address string `json:"address"`
	Label   string `json:"label,omitempty"`
}

type phoneJSON struct {
	Number string `json:"number"`
	Label  string `json:"label,omitempty"`
}

type addressJSON struct {
	Street     string `json:"street,omitempty"`
	City       string `json:"city,omitempty"`
	Region     string `json:"region,omitempty"`
	PostalCode string `json:"postalCode,omitempty"`
	Country    string `json:"country,omitempty"`
	Label      string `json:"label,omitempty"`
}

type contactJSON struct {
	ID             string        `json:"id"`
	Account        string        `json:"account"`
	Name           string        `json:"name"`
	DisplayName    string        `json:"displayName,omitempty"`
	GivenName      string        `json:"givenName,omitempty"`
	FamilyName     string        `json:"familyName,omitempty"`
	Nickname       string        `json:"nickname,omitempty"`
	Organization   string        `json:"organization,omitempty"`
	JobTitle       string        `json:"jobTitle,omitempty"`
	Emails         []emailJSON   `json:"emails"`
	Phones         []phoneJSON   `json:"phones"`
	Addresses      []addressJSON `json:"addresses"`
	Birthday       string        `json:"birthday,omitempty"`
	URLs           []string      `json:"urls"`
	Notes          string        `json:"notes,omitempty"`
	NotesTruncated bool          `json:"notesTruncated,omitempty"`
	Groups         []groupJSON   `json:"groups"`
}

func (t readTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolRead, command.ErrInvalidArgs)
	}
	l, err := t.x.Get(ctx, in.ID)
	if err != nil {
		account, _, _, _ := ParseRef(in.ID) // an invalid reference names no account
		return command.Output{}, toolError(ToolRead, account, err)
	}
	// The names of its groups, when the account tells them: a failure
	// leaves the ids alone.
	names := map[string]string{}
	if len(l.Groups) > 0 {
		if groups, err := t.x.Groups(ctx, l.Account); err == nil {
			for _, g := range groups {
				names[g.ID] = g.Name
			}
		}
	}
	notes, cut := cutText(l.Notes, MaxNotesChars)
	c := contactJSON{
		ID: l.Ref(), Account: l.Account, Name: Name(l.Contact),
		DisplayName: l.DisplayName, GivenName: l.GivenName, FamilyName: l.FamilyName, Nickname: l.Nickname,
		Organization: l.Organization, JobTitle: l.JobTitle, Birthday: l.Birthday, Notes: notes, NotesTruncated: cut,
		Emails: make([]emailJSON, 0, len(l.Emails)), Phones: make([]phoneJSON, 0, len(l.Phones)),
		Addresses: make([]addressJSON, 0, len(l.Addresses)), URLs: append([]string{}, l.URLs...),
		Groups: make([]groupJSON, 0, len(l.Groups)),
	}
	for _, e := range l.Emails {
		c.Emails = append(c.Emails, emailJSON{Address: e.Address, Label: string(e.Label)})
	}
	for _, p := range l.Phones {
		c.Phones = append(c.Phones, phoneJSON{Number: p.Number, Label: string(p.Label)})
	}
	for _, a := range l.Addresses {
		c.Addresses = append(c.Addresses, addressJSON{
			Street: a.Street, City: a.City, Region: a.Region, PostalCode: a.PostalCode, Country: a.Country, Label: string(a.Label),
		})
	}
	for _, g := range l.Groups {
		c.Groups = append(c.Groups, groupJSON{ID: GroupRef(l.Account, l.Stamp, g), Account: l.Account, Name: names[g]})
	}
	return output(ToolRead, struct {
		Contact contactJSON `json:"contact"`
	}{c})
}

// cutText cuts s to at most n runes.
func cutText(s string, n int) (string, bool) {
	if utf8.RuneCountInString(s) <= n {
		return s, false
	}
	return string([]rune(s)[:n]), true
}

// Shared.

// invalid are the errors due to the model's arguments.
var invalid = []error{ErrUnknownAccount, ErrInvalidRef, ErrInvalidQuery, ErrAccountRequired, ErrContactNotFound, ErrInvalidContact}

// told are the module's own errors whose whole text the model may read:
// they never carry what a server said.
var told = []error{ErrUnknownAccount, ErrInvalidRef, ErrInvalidQuery, ErrAccountRequired}

// toolError wraps an error of the use cases for the core: the model's
// mistakes are invalid arguments, the rest a failure told by its sentinel.
// Either keeps the error's code (Code, naming the account), which the core
// gives the interface (command.Result.Error); the model reads the text
// only.
func toolError(tool, account string, err error) error {
	coded := Code(account, err)
	chain := []error{err}
	if coded != nil {
		chain = []error{coded}
	}
	for _, e := range invalid {
		if !errors.Is(err, e) {
			continue
		}
		text := fmt.Sprintf("%s: %s: %s", tool, command.ErrInvalidArgs, reason(err))
		return &codedError{text: text, chain: append([]error{command.ErrInvalidArgs}, chain...)}
	}
	text := fmt.Sprintf("%s: %s", tool, reason(err))
	if coded == nil {
		// No code: the chain, which may carry what a server said, is dropped.
		return errors.New(text)
	}
	return &codedError{text: text, chain: chain}
}

// codedError is a tool's error whose text is what the model reads and
// whose chain holds what the core reads: ErrInvalidArgs, the code.
type codedError struct {
	text  string
	chain []error
}

func (e *codedError) Error() string   { return e.text }
func (e *codedError) Unwrap() []error { return e.chain }

// reasons are the errors whose sentinel text the model may read, never
// the wrapped chain, which may carry what a server said.
var reasons = []error{
	ErrNoAccount, ErrInvalidAccount, ErrScopeMissing, ErrAuthFailed, ErrUnreachable, ErrTLS,
	ErrContactNotFound, ErrContactChanged, ErrReadOnly, ErrInvalidContact,
	ErrAutomationDenied, ErrAppUnavailable, ErrAppAccountMissing, ErrTLSRequired, ErrPathNotAllowed,
	context.DeadlineExceeded, context.Canceled,
}

// errAccountFailed is told for any other failure of an account.
var errAccountFailed = errors.New("contacts: the account failed")

// reason is the text of a failure the model reads: the whole text of the
// module's own errors, else the sentinel it wraps.
func reason(err error) string {
	for _, e := range told {
		if errors.Is(err, e) {
			return err.Error()
		}
	}
	for _, e := range reasons {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return errAccountFailed.Error()
}

// output is compact JSON, "<" and ">" left as they are for the model.
func output(tool string, v any) (command.Output, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", tool, err)
	}
	return command.Output{Text: strings.TrimSuffix(b.String(), "\n")}, nil
}
