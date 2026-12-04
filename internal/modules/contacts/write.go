package contacts

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// ViewContact is the approval view of the writes: the contact the write
// applies to, from the details, beside the arguments.
const ViewContact ports.ViewType = "contacts"

// The approval details of a write (ADR 0081, § Tools and preparation):
// the contact as Prepare read it (or as the creation names it), its
// account and the fields the write sets. They are plain text, cleaned
// (detailText), shown and never journaled.
const (
	DetailName    = "contactName"
	DetailAccount = "contactAccount"
	// DetailFields are the fields the write sets, by their argument name,
	// joined by ", " in the order of the schema.
	DetailFields = "contactFields"
)

// maxDetailRunes bounds one approval detail.
const maxDetailRunes = 200

// writeEffects: a write acts on the world; its result is the tool's own:
// the reference and the fields the model wrote.
var writeEffects = command.Effects{Impact: command.SideEffect, Output: command.Trusted}

// errReserved: the model set a field Prepare fills in.
var errReserved = fmt.Errorf("%w: account and version are filled in by the assistant; never set them", ErrInvalidQuery)

const labelProperty = `"label": {"type": "string", "enum": ["home", "work", "mobile", "other"]}`

const line = `"pattern": "^[^\\r\\n]*$"`

const contactProperties = `
    "displayName": {"type": "string", "maxLength": 300, ` + line + `, "description": "The name the contact is shown with."},
    "givenName": {"type": "string", "maxLength": 200, ` + line + `},
    "familyName": {"type": "string", "maxLength": 200, ` + line + `},
    "nickname": {"type": "string", "maxLength": 200, ` + line + `},
    "organization": {"type": "string", "maxLength": 300, ` + line + `},
    "jobTitle": {"type": "string", "maxLength": 300, ` + line + `},
    "emails": {"type": "array", "maxItems": 50, "items": {"type": "object", "required": ["address"], "properties": {
      "address": {"type": "string", "format": "email", "maxLength": 320}, ` + labelProperty + `}, "additionalProperties": false}},
    "phones": {"type": "array", "maxItems": 50, "items": {"type": "object", "required": ["number"], "properties": {
      "number": {"type": "string", "minLength": 1, "maxLength": 64, ` + line + `}, ` + labelProperty + `}, "additionalProperties": false}},
    "addresses": {"type": "array", "maxItems": 20, "items": {"type": "object", "properties": {
      "street": {"type": "string", "maxLength": 500},
      "city": {"type": "string", "maxLength": 200, ` + line + `},
      "region": {"type": "string", "maxLength": 200, ` + line + `},
      "postalCode": {"type": "string", "maxLength": 32, ` + line + `},
      "country": {"type": "string", "maxLength": 200, ` + line + `}, ` + labelProperty + `}, "additionalProperties": false}},
    "birthday": {"type": "string", "pattern": "^((\\d{4}|-)-\\d\\d-\\d\\d)?$", "description": "YYYY-MM-DD, or --MM-DD without a year."},
    "urls": {"type": "array", "maxItems": 20, "items": {"type": "string", "minLength": 1, "maxLength": 2000}},
    "notes": {"type": "string", "maxLength": 20000, "description": "Plain text."}`

const createSchema = `{
  "type": "object",
  "properties": {
    "account": {"type": "string", "pattern": "^[a-z0-9_]{1,32}$", "description": "The contacts account the contact is added to, by its id; required when the user has several that can be written."},` + contactProperties + `
  },
  "additionalProperties": false
}`

// updateSchema is flat, the fields beside the id: a field left out is
// unchanged (the approval form takes no list of objects below the top
// level).
const updateSchema = `{
  "type": "object",
  "required": ["id"],
  "properties": {
    "id": {"type": "string", "minLength": 3, "description": "The contact's id, as contacts.list, contacts.search or contacts.read gave it."},` + contactProperties + `,
    "account": {"type": "string", "description": "Filled in by the assistant; never set it."},
    "version": {"type": "string", "description": "Filled in by the assistant; never set it."}
  },
  "additionalProperties": false
}`

// writeNote ends the descriptions of the writes.
const writeNote = " The user approves every change before it is made."

// fieldNames are the fields of a contact a write takes, in the order of
// the schema.
var fieldNames = []string{
	"displayName", "givenName", "familyName", "nickname", "organization", "jobTitle",
	"emails", "phones", "addresses", "birthday", "urls", "notes",
}

// contactFields are the fields of a contact a tool takes.
type contactFields struct {
	DisplayName  *string        `json:"displayName"`
	GivenName    *string        `json:"givenName"`
	FamilyName   *string        `json:"familyName"`
	Nickname     *string        `json:"nickname"`
	Organization *string        `json:"organization"`
	JobTitle     *string        `json:"jobTitle"`
	Emails       *[]emailJSON   `json:"emails"`
	Phones       *[]phoneJSON   `json:"phones"`
	Addresses    *[]addressJSON `json:"addresses"`
	Birthday     *string        `json:"birthday"`
	URLs         *[]string      `json:"urls"`
	Notes        *string        `json:"notes"`
}

// patch checks the fields and makes their patch.
func (f contactFields) patch() (Patch, error) {
	p := Patch{
		DisplayName: trimmed(f.DisplayName), GivenName: trimmed(f.GivenName), FamilyName: trimmed(f.FamilyName),
		Nickname: trimmed(f.Nickname), Organization: trimmed(f.Organization), JobTitle: trimmed(f.JobTitle),
		Birthday: trimmed(f.Birthday), Notes: f.Notes,
	}
	if p.Birthday != nil && *p.Birthday != "" {
		if _, _, _, err := ParseBirthday(*p.Birthday); err != nil {
			return Patch{}, fmt.Errorf("%w: the birthday %q is not a date YYYY-MM-DD or --MM-DD", ErrInvalidQuery, *p.Birthday)
		}
	}
	if f.Emails != nil {
		emails := make([]Email, 0, len(*f.Emails))
		for _, e := range *f.Emails {
			a := strings.TrimSpace(e.Address)
			if a == "" || !strings.Contains(a, "@") {
				return Patch{}, fmt.Errorf("%w: %q is not an email address", ErrInvalidQuery, e.Address)
			}
			emails = append(emails, Email{Address: a, Label: ParseLabel(e.Label)})
		}
		p.Emails = &emails
	}
	if f.Phones != nil {
		phones := make([]Phone, 0, len(*f.Phones))
		for _, ph := range *f.Phones {
			n := strings.TrimSpace(ph.Number)
			if n == "" {
				return Patch{}, fmt.Errorf("%w: a phone number is empty", ErrInvalidQuery)
			}
			phones = append(phones, Phone{Number: n, Label: ParseLabel(ph.Label)})
		}
		p.Phones = &phones
	}
	if f.Addresses != nil {
		addresses := make([]Address, 0, len(*f.Addresses))
		for _, a := range *f.Addresses {
			addresses = append(addresses, Address{
				Street: strings.TrimSpace(a.Street), City: strings.TrimSpace(a.City), Region: strings.TrimSpace(a.Region),
				PostalCode: strings.TrimSpace(a.PostalCode), Country: strings.TrimSpace(a.Country), Label: ParseLabel(a.Label),
			})
		}
		p.Addresses = &addresses
	}
	if f.URLs != nil {
		urls := make([]string, 0, len(*f.URLs))
		for _, u := range *f.URLs {
			if u = strings.TrimSpace(u); u != "" {
				urls = append(urls, u)
			}
		}
		p.URLs = &urls
	}
	return p, nil
}

// names are the fields f sets, in the order of the schema.
func (f contactFields) names() []string {
	set := []bool{
		f.DisplayName != nil, f.GivenName != nil, f.FamilyName != nil, f.Nickname != nil, f.Organization != nil, f.JobTitle != nil,
		f.Emails != nil, f.Phones != nil, f.Addresses != nil, f.Birthday != nil, f.URLs != nil, f.Notes != nil,
	}
	var out []string
	for i, ok := range set {
		if ok {
			out = append(out, fieldNames[i])
		}
	}
	return out
}

func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	return &t
}

// draftOf is the new contact p describes.
func draftOf(p Patch) Draft {
	c := p.Apply(Contact{})
	return Draft{
		DisplayName: c.DisplayName, GivenName: c.GivenName, FamilyName: c.FamilyName, Nickname: c.Nickname,
		Organization: c.Organization, JobTitle: c.JobTitle,
		Emails: c.Emails, Phones: c.Phones, Addresses: c.Addresses,
		Birthday: c.Birthday, URLs: c.URLs, Notes: c.Notes,
	}
}

// Creating.

type createTool struct{ x *Directory }

var _ command.Preparer = createTool{}

func (createTool) Spec() command.Spec {
	return command.Spec{
		Name: ToolCreate,
		Description: "Add a contact to one of the user's contacts accounts, in its default address book. " +
			"Give at least a name, an organization or an email address. " +
			`The result is {"created": true, "id", "account"}.` + writeNote,
		InputSchema: json.RawMessage(createSchema),
		Activity:    &command.Activity{Object: "displayName"},
		View:        ViewContact,
		Fixed:       []string{"account"},
	}
}

func (createTool) Effects() command.Effects { return writeEffects }

type createArgs struct {
	Account string `json:"account"`
	contactFields
}

// draft checks the fields of a creation and makes its draft.
func (createTool) draft(in createArgs) (Draft, error) {
	p, err := in.patch()
	if err != nil {
		return Draft{}, err
	}
	d := draftOf(p)
	if Name(d.Contact()) == "" {
		return Draft{}, fmt.Errorf("%w: a contact needs a name, an organization or an email address", ErrInvalidQuery)
	}
	return d, nil
}

// target is the account a creation writes in: the one named, else the
// only enabled one that can be written.
func (t createTool) target(name string) (Account, error) {
	if name != "" {
		acc, err := t.x.Account(name)
		if err != nil {
			return Account{}, err
		}
		if !t.x.Writable(acc) {
			return Account{}, fmt.Errorf("%w: the kind %s is read-only", ErrReadOnly, acc.Kind)
		}
		return acc, nil
	}
	all, err := t.x.Accounts()
	if err != nil {
		return Account{}, err
	}
	var writable, ids []string
	var only Account
	for _, acc := range all {
		ids = append(ids, acc.ID)
		if t.x.Writable(acc) {
			writable = append(writable, acc.ID)
			only = acc
		}
	}
	switch len(writable) {
	case 0:
		return Account{ID: strings.Join(ids, ", ")}, fmt.Errorf("%w: no contacts account can be written", ErrReadOnly)
	case 1:
		return only, nil
	}
	return Account{}, fmt.Errorf("%w; the accounts that can be written are: %s", ErrAccountRequired, strings.Join(writable, ", "))
}

// Prepare fills in the account from the settings only (ADR 0081, § Tools
// and preparation): the one named, else the only enabled writable one. A
// kind without an editor is refused before the approval. The details name
// the contact and its account. Nothing is read from the source.
func (t createTool) Prepare(_ context.Context, args json.RawMessage) (command.Prepared, error) {
	var fields map[string]json.RawMessage
	var in createArgs
	if json.Unmarshal(args, &fields) != nil || json.Unmarshal(args, &in) != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", ToolCreate, command.ErrInvalidArgs)
	}
	d, err := t.draft(in)
	if err != nil {
		return command.Prepared{}, toolError(ToolCreate, in.Account, err)
	}
	acc, err := t.target(in.Account)
	if err != nil {
		name := in.Account
		if name == "" {
			name = acc.ID
		}
		return command.Prepared{}, toolError(ToolCreate, name, err)
	}
	fields["account"], _ = json.Marshal(acc.ID) // a string always marshals
	out, err := json.Marshal(fields)
	if err != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", ToolCreate, err)
	}
	return command.Prepared{Args: out, Details: details(Name(d.Contact()), acc.ID, in.names())}, nil
}

// Run creates the approved contact in the prepared account.
func (t createTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in createArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolCreate, command.ErrInvalidArgs)
	}
	d, err := t.draft(in)
	if err != nil {
		return command.Output{}, toolError(ToolCreate, in.Account, err)
	}
	if in.Account == "" {
		return command.Output{}, toolError(ToolCreate, "", ErrAccountRequired)
	}
	acc, err := t.target(in.Account)
	if err != nil {
		return command.Output{}, toolError(ToolCreate, in.Account, err)
	}
	ed, err := t.x.d.Editor(acc)
	if err != nil {
		return command.Output{}, toolError(ToolCreate, acc.ID, err)
	}
	id, err := ed.Create(ctx, d)
	if err != nil {
		return command.Output{}, toolError(ToolCreate, acc.ID, err)
	}
	return output(ToolCreate, struct {
		Created bool   `json:"created"`
		ID      string `json:"id"`
		Account string `json:"account"`
	}{true, Ref(acc.ID, acc.Stamp, id), acc.ID})
}

// Updating.

type updateTool struct{ x *Directory }

var _ command.Preparer = updateTool{}

func (updateTool) Spec() command.Spec {
	return command.Spec{
		Name: ToolUpdate,
		Description: "Change one of the user's contacts: the fields given beside its id change, the others stay; an empty string clears a text field. " +
			"A list (emails, phones, addresses, urls) replaces the whole list: read the contact first and give every item it keeps. " +
			"A contact changed since it was read is never overwritten: read it again. " +
			`The result is {"updated": true, "id"}.` + writeNote,
		InputSchema: json.RawMessage(updateSchema),
		Activity:    &command.Activity{Object: "displayName"},
		View:        ViewContact,
		Fixed:       []string{"id", "account", "version"},
	}
}

func (updateTool) Effects() command.Effects { return writeEffects }

type updateArgs struct {
	ID      string `json:"id"`
	Account string `json:"account"`
	Version string `json:"version"`
	contactFields
}

// patch checks the fields of an update and makes its patch.
func (updateTool) patch(in updateArgs) (Patch, error) {
	p, err := in.patch()
	if err != nil {
		return Patch{}, err
	}
	if p.Empty() {
		return Patch{}, fmt.Errorf("%w: the patch changes nothing", ErrInvalidQuery)
	}
	return p, nil
}

// Prepare checks the patch, then reads the contact once (ADR 0081, § Tools
// and preparation): the account of the reference, stamp checked; a kind
// without an editor refused before anything is read; then one read-only
// Get within LookupTimeout. The prepared arguments name that contact, its
// account and its version; the details show it.
func (t updateTool) Prepare(ctx context.Context, args json.RawMessage) (command.Prepared, error) {
	var fields map[string]json.RawMessage
	var in updateArgs
	if json.Unmarshal(args, &fields) != nil || json.Unmarshal(args, &in) != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", ToolUpdate, command.ErrInvalidArgs)
	}
	for _, reserved := range []string{"account", "version"} {
		if _, set := fields[reserved]; set {
			return command.Prepared{}, toolError(ToolUpdate, "", errReserved)
		}
	}
	if _, err := t.patch(in); err != nil {
		return command.Prepared{}, toolError(ToolUpdate, "", err)
	}
	acc, id, err := t.x.Resolve(in.ID)
	if err != nil {
		name, _, _, _ := ParseRef(in.ID) // an invalid reference names no account
		return command.Prepared{}, toolError(ToolUpdate, name, err)
	}
	if !t.x.Writable(acc) {
		return command.Prepared{}, toolError(ToolUpdate, acc.ID, fmt.Errorf("%w: the kind %s is read-only", ErrReadOnly, acc.Kind))
	}
	c, err := t.x.lookup(ctx, acc, id)
	if err != nil {
		return command.Prepared{}, toolError(ToolUpdate, acc.ID, err)
	}
	fields["id"], _ = json.Marshal(Ref(acc.ID, acc.Stamp, c.ID)) // strings always marshal
	fields["account"], _ = json.Marshal(acc.ID)
	fields["version"], _ = json.Marshal(c.Version)
	out, err := json.Marshal(fields)
	if err != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", ToolUpdate, err)
	}
	return command.Prepared{Args: out, Details: details(Name(c), acc.ID, in.names())}, nil
}

// lookup reads one contact within LookupTimeout, even if the adapter
// ignores its context.
func (x *Directory) lookup(ctx context.Context, acc Account, id ContactID) (Contact, error) {
	ctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	type found struct {
		c   Contact
		err error
	}
	done := make(chan found, 1)
	go func() {
		book, err := x.d.OpenBook(acc)
		if err != nil {
			done <- found{err: err}
			return
		}
		c, err := book.Get(ctx, id)
		done <- found{c, err}
	}()
	select {
	case f := <-done:
		if f.err == nil && f.c.ID == "" {
			f.c.ID = id
		}
		return f.c, f.err
	case <-ctx.Done():
		return Contact{}, fmt.Errorf("contacts: %w", ctx.Err())
	}
}

// Run writes the approved patch with the prepared version: a contact
// changed since is contacts.contact_changed, never overwritten.
func (t updateTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in updateArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolUpdate, command.ErrInvalidArgs)
	}
	p, err := t.patch(in)
	if err != nil {
		return command.Output{}, toolError(ToolUpdate, "", err)
	}
	acc, id, err := t.x.Resolve(in.ID)
	if err != nil {
		name, _, _, _ := ParseRef(in.ID)
		return command.Output{}, toolError(ToolUpdate, name, err)
	}
	if in.Account != acc.ID {
		return command.Output{}, toolError(ToolUpdate, acc.ID, fmt.Errorf("%w: the account is not the contact's", ErrInvalidQuery))
	}
	ed, err := t.x.d.Editor(acc)
	if err != nil {
		return command.Output{}, toolError(ToolUpdate, acc.ID, err)
	}
	if err := ed.Update(ctx, id, p, in.Version); err != nil {
		return command.Output{}, toolError(ToolUpdate, acc.ID, err)
	}
	return output(ToolUpdate, struct {
		Updated bool   `json:"updated"`
		ID      string `json:"id"`
	}{true, in.ID})
}

// details are the approval details of a write.
func details(name, account string, fields []string) map[string]string {
	return map[string]string{
		DetailName: detailText(name), DetailAccount: account, DetailFields: strings.Join(fields, ", "),
	}
}

// detailText is external text made safe to show on one line, as ADR 0026
// says: valid UTF-8, C0 and C1 controls and the line and paragraph
// separators (U+2028, U+2029) turned into spaces, the bidi marks,
// overrides and isolates (U+200E, U+200F, U+061C, U+202A–U+202E,
// U+2066–U+2069) removed, spaces collapsed, at most maxDetailRunes runes.
func detailText(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.Map(func(r rune) rune {
		switch {
		case r < 0x20, r >= 0x7f && r <= 0x9f, r == 0x2028, r == 0x2029:
			return ' '
		case r == 0x200e, r == 0x200f, r == 0x061c, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxDetailRunes {
		s = string([]rune(s)[:maxDetailRunes])
	}
	return s
}
