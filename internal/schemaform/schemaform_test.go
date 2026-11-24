package schemaform_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/schemaform"
)

const settings = `{
  "type": "object",
  "required": ["name"],
  "properties": {
    "name": {"type": "string", "minLength": 2},
    "retention": {"type": "integer", "minimum": 1, "maximum": 365, "default": 30},
    "enabled": {"type": "boolean"},
    "mode": {"type": "string", "enum": ["fast", "safe"]},
    "email": {"type": "string", "format": "email"},
    "token": {"type": "string", "format": "password"},
    "patterns": {"type": "array", "items": {"type": "string"}},
    "advanced": {"type": "object", "properties": {"verbose": {"type": "boolean"}, "key": {"type": "string", "format": "password"}}}
  },
  "additionalProperties": false
}`

func TestSubset(t *testing.T) {
	if err := schemaform.CheckSubset(json.RawMessage(settings)); err != nil {
		t.Fatalf("supported schema refused: %v", err)
	}
	cases := map[string]string{
		`{"type":"array"}`: "type",
		`{"type":"object","properties":{"a":{"oneOf":[{"type":"string"}]}}}`:                                                                                        "type",
		`{"type":"object","properties":{"a":{"type":"string","oneOf":[]}}}`:                                                                                         "oneOf",
		`{"type":"object","properties":{"a":{"$ref":"#/x"}}}`:                                                                                                       "type",
		`{"type":"object","properties":{"a":{"type":"string","format":"ipv4"}}}`:                                                                                    "format",
		`{"type":"object","properties":{"a":{"type":"array","items":{"type":"object"}}}}`:                                                                           "properties",
		`{"type":"object","properties":{"s":{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","properties":{"x":{"type":"string"}}}}}}}}`: "type",
		`{"type":"object","properties":{"a":{"type":"object","properties":{"b":{"type":"object"}}}}}`:                                                               "type",
		`{"type":"object","if":{},"properties":{}}`:                                                                                                                 "if",
	}
	for schema, keyword := range cases {
		err := schemaform.CheckSubset(json.RawMessage(schema))
		coded, ok := errcode.As(err)
		if !ok || coded.Code != errcode.FormUnsupportedSchema || coded.Params["keyword"] != keyword {
			t.Errorf("%s: %v, want keyword %s", schema, err, keyword)
		}
	}
}

func TestValidateGivesFieldErrors(t *testing.T) {
	s, err := schemaform.Compile("test", json.RawMessage(settings))
	if err != nil {
		t.Fatal(err)
	}
	fields, err := schemaform.Validate(s, json.RawMessage(`{"retention": 0, "email": "nope", "mode": "x", "extra": 1}`))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]errcode.FieldError{}
	for _, f := range fields {
		got[f.InstancePath+" "+f.Keyword] = f
	}
	if f := got[" required"]; f.Params["missingProperty"] != "name" {
		t.Errorf("required: %+v", fields)
	}
	if f := got["/retention minimum"]; f.Params["limit"] != "1" {
		t.Errorf("minimum: %+v", fields)
	}
	if _, ok := got["/email format"]; !ok {
		t.Errorf("format not asserted: %+v", fields)
	}
	if _, ok := got["/mode enum"]; !ok {
		t.Errorf("enum: %+v", fields)
	}
	if _, ok := got[" additionalProperties"]; !ok {
		t.Errorf("additionalProperties: %+v", fields)
	}
	ok, err := schemaform.Validate(s, json.RawMessage(`{"name": "Kleia", "retention": 30}`))
	if err != nil || ok != nil {
		t.Errorf("valid value: %+v %v", ok, err)
	}
	if _, err := schemaform.Validate(s, json.RawMessage(`{`)); err == nil {
		t.Error("invalid JSON accepted")
	}
}

func TestSecrets(t *testing.T) {
	got := schemaform.Secrets(json.RawMessage(settings))
	if len(got) != 2 || got[0] != "/advanced/key" || got[1] != "/token" {
		t.Errorf("%v", got)
	}
}

const groups = `{
  "type": "object",
  "required": ["guests"],
  "properties": {
    "guests": {"type": "array", "minItems": 1, "maxItems": 3, "items": {
      "type": "object", "required": ["name"],
      "properties": {"name": {"type": "string"}, "email": {"type": "string", "format": "email"}, "diet": {"enum": ["none", "vegan"]}}}},
    "parking": {"type": "boolean", "title": "Parking"},
    "room": {"type": "string", "enum": ["A", "B"]}
  },
  "allOf": [
    {"if": {"properties": {"parking": {"const": true}}, "required": ["parking"]},
     "then": {"properties": {"plate": {"type": "string", "minLength": 2}}, "required": ["plate"]}},
    {"if": {"properties": {"room": {"const": "B"}}, "required": ["room"]},
     "then": {"required": ["guests"]}}
  ]
}`

func TestRepeatedGroupsAndConditionals(t *testing.T) {
	if err := schemaform.CheckSubset(json.RawMessage(groups)); err != nil {
		t.Fatalf("supported schema refused: %v", err)
	}
	s, err := schemaform.Compile("groups", json.RawMessage(groups))
	if err != nil {
		t.Fatal(err)
	}
	valid := []string{
		`{"guests": [{"name": "Ann"}, {"name": "Bob", "email": "bob@example.com"}]}`,
		`{"guests": [{"name": "Ann"}], "parking": false}`,
		`{"guests": [{"name": "Ann"}], "parking": true, "plate": "AB-123"}`,
	}
	for _, v := range valid {
		if fields, err := schemaform.Validate(s, json.RawMessage(v)); err != nil || fields != nil {
			t.Errorf("%s: %+v %v", v, fields, err)
		}
	}
	invalid := map[string]string{
		`{"guests": []}`: " minItems",
		`{"guests": [{"email": "a@example.com"}]}`:                   "/guests/0 required",
		`{"guests": [{"name": "Ann", "email": "nope"}]}`:             "/guests/0/email format",
		`{"guests": [{"name": "Ann"}], "parking": true}`:             " required",
		`{"guests": [{"name": "A"}], "parking": true, "plate": "A"}`: "/plate minLength",
	}
	for v, want := range invalid {
		fields, err := schemaform.Validate(s, json.RawMessage(v))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, f := range fields {
			path := f.InstancePath
			if path == "/guests" && f.Keyword == "minItems" {
				path = ""
			}
			if path+" "+f.Keyword == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: %+v, want %s", v, fields, want)
		}
	}
}

func TestConditionalsOutsideTheOneForm(t *testing.T) {
	base := func(allOf string) string {
		return `{"type":"object","properties":{"p":{"type":"boolean"},"r":{"enum":["A","B"]},"s":{"type":"string"}},"allOf":` + allOf + `}`
	}
	ok := `{"if":{"properties":{"p":{"const":true}},"required":["p"]},"then":{"properties":{"x":{"type":"string"}}}}`
	cases := map[string][2]string{
		base(`[]`):  {"/allOf", "allOf"},
		base(`{}`):  {"/allOf", "allOf"},
		base(`[1]`): {"/allOf/0", "schema"},
		base(`[{"if":{"properties":{"p":{"const":true}},"required":["p"]},"then":{},"else":{}}]`): {"/allOf/0", "else"},
		base(`[{"then":{}}]`): {"/allOf/0", "if"},
		base(`[{"if":{"properties":{"p":{"const":true},"r":{"const":"A"}},"required":["p"]},"then":{}}]`):                                                {"/allOf/0/if", "properties"},
		base(`[{"if":{"properties":{"p":{"const":true}}},"then":{}}]`):                                                                                   {"/allOf/0/if", "required"},
		base(`[{"if":{"properties":{"p":{"enum":[true]}},"required":["p"]},"then":{}}]`):                                                                 {"/allOf/0/if/properties/p", "enum"},
		base(`[{"if":{"properties":{"p":{"const":"yes"}},"required":["p"]},"then":{}}]`):                                                                 {"/allOf/0/if/properties/p", "const"},
		base(`[{"if":{"properties":{"r":{"const":"C"}},"required":["r"]},"then":{}}]`):                                                                   {"/allOf/0/if/properties/r", "const"},
		base(`[{"if":{"properties":{"s":{"const":"x"}},"required":["s"]},"then":{}}]`):                                                                   {"/allOf/0/if/properties/s", "const"},
		base(`[{"if":{"properties":{"z":{"const":1}},"required":["z"]},"then":{}}]`):                                                                     {"/allOf/0/if/properties/z", "const"},
		base(`[{"if":{"properties":{"p":{"const":true}},"required":["p"]},"then":{"properties":{"s":{"type":"string"}}}}]`):                              {"/allOf/0/then/properties/s", "properties"},
		base(`[{"if":{"properties":{"p":{"const":true}},"required":["p"]},"then":{"properties":{"o":{"type":"object"}}}}]`):                              {"/allOf/0/then/properties/o", "type"},
		base(`[{"if":{"properties":{"p":{"const":true}},"required":["p"]},"then":{"required":["nope"]}}]`):                                               {"/allOf/0/then", "required"},
		base(`[{"if":{"properties":{"p":{"const":true}},"required":["p"]},"then":{"oneOf":[]}}]`):                                                        {"/allOf/0/then", "oneOf"},
		`{"type":"object","additionalProperties":false,"properties":{"p":{"type":"boolean"}},"allOf":[` + ok + `]}`:                                      {"/", "additionalProperties"},
		`{"type":"object","properties":{"s":{"type":"object","properties":{},"allOf":[` + ok + `]}}}`:                                                    {"/s", "allOf"},
		`{"type":"object","properties":{"g":{"type":"array","items":{"type":"object","properties":{"a":{"type":"array","items":{"type":"string"}}}}}}}`:  {"/g/items/a", "type"},
		`{"type":"object","properties":{"g":{"type":"array","items":{"type":"object","additionalProperties":{},"properties":{"a":{"type":"string"}}}}}}`: {"/g/items", "additionalProperties"},
		`{"type":"object","properties":{"g":{"type":"array","items":{"type":"object","properties":{"a":1}}}}}`:                                           {"/g/items/a", "schema"},
	}
	if err := schemaform.CheckSubset(json.RawMessage(base(`[` + ok + `]`))); err != nil {
		t.Fatalf("supported schema refused: %v", err)
	}
	for schema, want := range cases {
		err := schemaform.CheckSubset(json.RawMessage(schema))
		coded, ok := errcode.As(err)
		if !ok || coded.Code != errcode.FormUnsupportedSchema || coded.Params["path"] != want[0] || coded.Params["keyword"] != want[1] {
			t.Errorf("%s: %v, want %s %s", schema, err, want[0], want[1])
		}
	}
}

func TestSecretsInGroupsAndBranches(t *testing.T) {
	schema := `{"type":"object","properties":{
	  "p":{"type":"boolean"},
	  "g":{"type":"array","items":{"type":"object","properties":{"pw":{"type":"string","format":"password"}}}},
	  "t":{"type":"array","items":{"type":"string","format":"password"}}},
	  "allOf":[{"if":{"properties":{"p":{"const":true}},"required":["p"]},"then":{"properties":{"key":{"type":"string","format":"password"}}}}]}`
	got := schemaform.Secrets(json.RawMessage(schema))
	if strings.Join(got, " ") != "/g/items/pw /key /t/items" {
		t.Errorf("%v", got)
	}
}
