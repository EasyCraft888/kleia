package schemaform_test

import (
	"encoding/json"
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
		`{"type":"object","properties":{"a":{"oneOf":[{"type":"string"}]}}}`:                          "type",
		`{"type":"object","properties":{"a":{"type":"string","oneOf":[]}}}`:                           "oneOf",
		`{"type":"object","properties":{"a":{"$ref":"#/x"}}}`:                                         "type",
		`{"type":"object","properties":{"a":{"type":"string","format":"ipv4"}}}`:                      "format",
		`{"type":"object","properties":{"a":{"type":"array","items":{"type":"object"}}}}`:             "type",
		`{"type":"object","properties":{"a":{"type":"object","properties":{"b":{"type":"object"}}}}}`: "type",
		`{"type":"object","if":{},"properties":{}}`:                                                   "if",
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
