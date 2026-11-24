package schemaform_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/schemaform"
)

const uiSchema = `{
  "type": "object",
  "properties": {
    "notes": {"type": "string"},
    "email": {"type": "string", "format": "email"},
    "room": {"type": "string", "enum": ["A", "B"]},
    "people": {"type": "integer"},
    "days": {"type": "array", "items": {"type": "string", "enum": ["mon", "tue"]}},
    "tags": {"type": "array", "items": {"type": "string"}},
    "trip": {"type": "object", "properties": {"city": {"type": "string"}, "why": {"type": "string"}}}
  }
}`

func TestCheckUIAccepts(t *testing.T) {
	ok := []string{
		``,
		`null`,
		`{}`,
		`{"order": ["trip", "notes"]}`,
		`{"fields": {"notes": {"widget": "textarea", "placeholder": "Anything else?"}}}`,
		`{"fields": {"room": {"widget": "radio"}, "days": {"widget": "checkboxes"}, "people": {"placeholder": "2"}}}`,
		`{"fields": {"room": {"widget": "select"}}}`,
		`{"fields": {"trip": {"order": ["why", "city"], "fields": {"why": {"widget": "textarea"}}}}}`,
	}
	for _, ui := range ok {
		if err := schemaform.CheckUI(json.RawMessage(uiSchema), json.RawMessage(ui)); err != nil {
			t.Errorf("%s: %v", ui, err)
		}
	}
}

func TestCheckUIRefuses(t *testing.T) {
	long := strings.Repeat("x", schemaform.MaxPlaceholder+1)
	cases := map[string][2]string{
		`[]`:                                                              {"/ui", "json"},
		`{"theme": "dark"}`:                                               {"/ui", "theme"},
		`{"order": "notes"}`:                                              {"/ui/order", "order"},
		`{"order": ["nope"]}`:                                             {"/ui/order", "order"},
		`{"order": ["notes", "notes"]}`:                                   {"/ui/order", "order"},
		`{"fields": []}`:                                                  {"/ui/fields", "fields"},
		`{"fields": {"nope": {}}}`:                                        {"/ui/fields/nope", "field"},
		`{"fields": {"notes": "big"}}`:                                    {"/ui/fields/notes", "hint"},
		`{"fields": {"notes": {"x": 1}}}`:                                 {"/ui/fields/notes", "x"},
		`{"fields": {"notes": {"widget": "slider"}}}`:                     {"/ui/fields/notes", "widget"},
		`{"fields": {"email": {"widget": "textarea"}}}`:                   {"/ui/fields/email", "widget"},
		`{"fields": {"room": {"widget": "textarea"}}}`:                    {"/ui/fields/room", "widget"},
		`{"fields": {"notes": {"widget": "radio"}}}`:                      {"/ui/fields/notes", "widget"},
		`{"fields": {"tags": {"widget": "checkboxes"}}}`:                  {"/ui/fields/tags", "widget"},
		`{"fields": {"room": {"placeholder": "A"}}}`:                      {"/ui/fields/room", "placeholder"},
		`{"fields": {"notes": {"placeholder": 3}}}`:                       {"/ui/fields/notes", "placeholder"},
		`{"fields": {"notes": {"placeholder": "` + long + `"}}}`:          {"/ui/fields/notes", "placeholder"},
		`{"fields": {"trip": {"widget": "textarea"}}}`:                    {"/ui/fields/trip", "widget"},
		`{"fields": {"trip": {"fields": {"nope": {}}}}}`:                  {"/ui/fields/trip/fields/nope", "field"},
		`{"fields": {"trip": {"fields": {"city": {"widget": "radio"}}}}}`: {"/ui/fields/trip/fields/city", "widget"},
	}
	for ui, want := range cases {
		err := schemaform.CheckUI(json.RawMessage(uiSchema), json.RawMessage(ui))
		coded, ok := errcode.As(err)
		if !ok || coded.Code != errcode.FormUnsupportedSchema || coded.Params["path"] != want[0] || coded.Params["keyword"] != want[1] {
			t.Errorf("%s: %v, want %s %s", ui, err, want[0], want[1])
		}
	}
	if err := schemaform.CheckUI(json.RawMessage(`{`), json.RawMessage(`{}`)); err == nil {
		t.Error("unreadable schema accepted")
	}
}

func TestCheckUIOnGroupsAndBranches(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{
	  "p":{"type":"boolean"},
	  "g":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string"},"diet":{"enum":["a","b"]}}}}},
	  "allOf":[{"if":{"properties":{"p":{"const":true}},"required":["p"]},"then":{"properties":{"why":{"type":"string"}}}}]}`)
	ok := []string{
		`{"order": ["p", "why", "g"], "fields": {"why": {"widget": "textarea"}}}`,
		`{"fields": {"g": {"items": {"order": ["diet"], "fields": {"diet": {"widget": "radio"}}}}}}`,
		`{"fields": {"g": {}}}`,
	}
	for _, ui := range ok {
		if err := schemaform.CheckUI(schema, json.RawMessage(ui)); err != nil {
			t.Errorf("%s: %v", ui, err)
		}
	}
	bad := map[string][2]string{
		`{"fields": {"g": {"widget": "textarea"}}}`:                               {"/ui/fields/g", "widget"},
		`{"fields": {"g": {"items": []}}}`:                                        {"/ui/fields/g/items", "hint"},
		`{"fields": {"g": {"items": {"fields": {"nope": {}}}}}}`:                  {"/ui/fields/g/items/fields/nope", "field"},
		`{"fields": {"g": {"items": {"fields": {"name": {"widget": "radio"}}}}}}`: {"/ui/fields/g/items/fields/name", "widget"},
	}
	for ui, want := range bad {
		err := schemaform.CheckUI(schema, json.RawMessage(ui))
		coded, ok := errcode.As(err)
		if !ok || coded.Params["path"] != want[0] || coded.Params["keyword"] != want[1] {
			t.Errorf("%s: %v, want %s %s", ui, err, want[0], want[1])
		}
	}
}
