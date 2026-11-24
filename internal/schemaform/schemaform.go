// Package schemaform is the backend side of generated forms (ADR 0009): it
// checks that a JSON Schema stays within the supported subset, compiles it
// (Draft 2020-12, formats asserted, no external reference) and turns
// validation errors into per-field errors (instancePath, keyword, params),
// the same shape as ajv's in the frontend.
package schemaform

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/easycraft/kleia/internal/errcode"
)

// Formats supported for strings; "password" marks a secret field.
var formats = map[string]bool{"email": true, "uri": true, "date": true, "date-time": true, "password": true}

// Annotations allowed everywhere; "x-" extensions are allowed too.
var annotations = map[string]bool{
	"$schema": true, "$id": true, "$comment": true, "title": true, "description": true,
	"default": true, "examples": true, "readOnly": true, "writeOnly": true, "deprecated": true,
}

var primitives = map[string]bool{"string": true, "number": true, "integer": true, "boolean": true}

func unsupported(path, keyword string) error {
	if path == "" {
		path = "/"
	}
	return fmt.Errorf("schemaform: %w", errcode.New(errcode.FormUnsupportedSchema, "path", path, "keyword", keyword))
}

// CheckSubset refuses a schema outside the supported subset: an object of
// primitive fields (string with the formats email, uri, date, date-time,
// password; number; integer; boolean; enum), arrays of primitives, one level
// of nested objects (sections), arrays of objects of primitive fields
// (repeated groups, top level only) and conditional fields (ADR 0051);
// constraints required, minimum, maximum, minLength, maxLength, pattern,
// minItems, maxItems, default.
func CheckSubset(raw json.RawMessage) error {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return unsupported("", "json")
	}
	if root["type"] != "object" {
		return unsupported("", "type")
	}
	return checkObject(root, "", 0)
}

func keywords(s map[string]any, path string, allowed ...string) error {
	ok := map[string]bool{}
	for _, k := range allowed {
		ok[k] = true
	}
	keys := make([]string, 0, len(s))
	for k := range s {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !ok[k] && !annotations[k] && !strings.HasPrefix(k, "x-") {
			return unsupported(path, k)
		}
	}
	return nil
}

func checkObject(s map[string]any, path string, depth int) error {
	allowed := []string{"type", "properties", "required", "additionalProperties"}
	if depth == 0 {
		allowed = append(allowed, "allOf")
	}
	if err := keywords(s, path, allowed...); err != nil {
		return err
	}
	if _, set := s["allOf"]; set {
		if err := checkConditionals(s); err != nil {
			return err
		}
	}
	if ap, set := s["additionalProperties"]; set {
		if _, isBool := ap.(bool); !isBool {
			return unsupported(path, "additionalProperties")
		}
	}
	props, _ := s["properties"].(map[string]any)
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		field, ok := props[name].(map[string]any)
		if !ok {
			return unsupported(path+"/"+name, "schema")
		}
		if err := checkField(field, path+"/"+name, depth); err != nil {
			return err
		}
	}
	return nil
}

func checkField(s map[string]any, path string, depth int) error {
	typ, _ := s["type"].(string)
	switch {
	case typ == "object":
		if depth >= 1 {
			return unsupported(path, "type")
		}
		return checkObject(s, path, depth+1)
	case typ == "array":
		if err := keywords(s, path, "type", "items", "minItems", "maxItems", "uniqueItems"); err != nil {
			return err
		}
		items, ok := s["items"].(map[string]any)
		if !ok {
			return unsupported(path, "items")
		}
		itemType, _ := items["type"].(string)
		if itemType == "object" && depth == 0 {
			return checkItemObject(items, path+"/items")
		}
		if !primitives[itemType] {
			return unsupported(path+"/items", "type")
		}
		return checkPrimitive(items, path+"/items", itemType)
	case primitives[typ]:
		return checkPrimitive(s, path, typ)
	case typ == "" && s["enum"] != nil:
		return keywords(s, path, "enum")
	default:
		return unsupported(path, "type")
	}
}

// checkScalar accepts a primitive or enum field: the fields of a repeated
// group and of a conditional branch.
func checkScalar(s map[string]any, path string) error {
	typ, _ := s["type"].(string)
	switch {
	case primitives[typ]:
		return checkPrimitive(s, path, typ)
	case typ == "" && s["enum"] != nil:
		return keywords(s, path, "enum")
	default:
		return unsupported(path, "type")
	}
}

func checkScalars(props map[string]any, path string) error {
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		field, ok := props[name].(map[string]any)
		if !ok {
			return unsupported(path+"/"+name, "schema")
		}
		if err := checkScalar(field, path+"/"+name); err != nil {
			return err
		}
	}
	return nil
}

// checkItemObject checks the item of a repeated group: an object of
// primitive fields, no nesting.
func checkItemObject(s map[string]any, path string) error {
	if err := keywords(s, path, "type", "properties", "required", "additionalProperties"); err != nil {
		return err
	}
	if ap, set := s["additionalProperties"]; set {
		if _, isBool := ap.(bool); !isBool {
			return unsupported(path, "additionalProperties")
		}
	}
	props, _ := s["properties"].(map[string]any)
	if len(props) == 0 {
		return unsupported(path, "properties")
	}
	return checkScalars(props, path)
}

// checkConditionals checks the conditional fields of the root object, in
// the one form the subset accepts:
//
//	"allOf": [{"if": {"properties": {"f": {"const": v}}, "required": ["f"]},
//	           "then": {"properties": {…}, "required": […]}}]
//
// f is a top-level enum or boolean field and v one of its values; then adds
// primitive fields and may make fields required. No else.
func checkConditionals(root map[string]any) error {
	if root["additionalProperties"] == false {
		// Draft 2020-12: the fields of a branch would be "additional".
		return unsupported("", "additionalProperties")
	}
	list, ok := root["allOf"].([]any)
	if !ok || len(list) == 0 {
		return unsupported("/allOf", "allOf")
	}
	props, _ := root["properties"].(map[string]any)
	for i, entry := range list {
		path := "/allOf/" + strconv.Itoa(i)
		branch, ok := entry.(map[string]any)
		if !ok {
			return unsupported(path, "schema")
		}
		if err := strictly(branch, path, "if", "then"); err != nil {
			return err
		}
		cond, _ := branch["if"].(map[string]any)
		then, _ := branch["then"].(map[string]any)
		if cond == nil || then == nil {
			return unsupported(path, "if")
		}
		if err := checkCondition(cond, props, path+"/if"); err != nil {
			return err
		}
		if err := checkBranch(then, props, path+"/then"); err != nil {
			return err
		}
	}
	return nil
}

func checkCondition(cond, props map[string]any, path string) error {
	if err := strictly(cond, path, "properties", "required"); err != nil {
		return err
	}
	on, _ := cond["properties"].(map[string]any)
	if len(on) != 1 {
		return unsupported(path, "properties")
	}
	for name, v := range on {
		test, _ := v.(map[string]any)
		if err := strictly(test, path+"/properties/"+name, "const"); err != nil {
			return err
		}
		value, set := test["const"]
		field, _ := props[name].(map[string]any)
		if !set || field == nil || !fits(field, value) {
			return unsupported(path+"/properties/"+name, "const")
		}
		// Without "required", a missing field would satisfy the condition.
		req, _ := cond["required"].([]any)
		if len(req) != 1 || req[0] != name {
			return unsupported(path, "required")
		}
	}
	return nil
}

// fits says whether a condition value is one the field can take: one of its
// enum values, or a boolean for a boolean field.
func fits(field map[string]any, value any) bool {
	if field["type"] == "boolean" {
		_, ok := value.(bool)
		return ok
	}
	values, _ := field["enum"].([]any)
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

func checkBranch(then, props map[string]any, path string) error {
	if err := strictly(then, path, "properties", "required"); err != nil {
		return err
	}
	added, _ := then["properties"].(map[string]any)
	for name := range added {
		if _, exists := props[name]; exists {
			return unsupported(path+"/properties/"+name, "properties")
		}
	}
	if err := checkScalars(added, path+"/properties"); err != nil {
		return err
	}
	if r, set := then["required"]; set {
		req, ok := r.([]any)
		if !ok {
			return unsupported(path, "required")
		}
		for _, n := range req {
			name, _ := n.(string)
			_, top := props[name]
			_, here := added[name]
			if !top && !here {
				return unsupported(path, "required")
			}
		}
	}
	return nil
}

// strictly refuses any keyword outside allowed, annotations included.
func strictly(s map[string]any, path string, allowed ...string) error {
	if s == nil {
		return unsupported(path, "schema")
	}
	return strictKeys(s, path, allowed...)
}

func checkPrimitive(s map[string]any, path, typ string) error {
	var err error
	switch typ {
	case "string":
		err = keywords(s, path, "type", "enum", "minLength", "maxLength", "pattern", "format")
		if f, set := s["format"]; err == nil && set {
			if name, _ := f.(string); !formats[name] {
				err = unsupported(path, "format")
			}
		}
	case "number", "integer":
		err = keywords(s, path, "type", "enum", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum")
	default:
		err = keywords(s, path, "type")
	}
	return err
}

// Compile checks the subset then compiles the schema. Formats are asserted:
// the backend is the authority on the values it accepts.
func Compile(name string, raw json.RawMessage) (*jsonschema.Schema, error) {
	if err := CheckSubset(raw); err != nil {
		return nil, err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("schemaform: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.UseLoader(jsonschema.SchemeURLLoader{})
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	url := "mem://forms/" + name + ".json"
	if err := c.AddResource(url, doc); err != nil {
		return nil, fmt.Errorf("schemaform: %w", err)
	}
	s, err := c.Compile(url)
	if err != nil {
		return nil, fmt.Errorf("schemaform: %w", err)
	}
	return s, nil
}

// ErrInvalidJSON is returned for a value that is not JSON.
var ErrInvalidJSON = errors.New("schemaform: JSON invalide")

// Validate checks a value against a compiled schema. It returns the
// per-field errors (nil: valid).
func Validate(schema *jsonschema.Schema, value json.RawMessage) ([]errcode.FieldError, error) {
	if len(bytes.TrimSpace(value)) == 0 {
		value = json.RawMessage(`{}`)
	}
	if !json.Valid(value) {
		return nil, ErrInvalidJSON
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(value))
	if err != nil {
		return nil, fmt.Errorf("schemaform: %w", err)
	}
	err = schema.Validate(v)
	if err == nil {
		return nil, nil
	}
	var verr *jsonschema.ValidationError
	if !errors.As(err, &verr) {
		return nil, fmt.Errorf("schemaform: %w", err)
	}
	return Fields(verr), nil
}

// Fields flattens a validation error into per-field errors, ajv style.
func Fields(verr *jsonschema.ValidationError) []errcode.FieldError {
	var out []errcode.FieldError
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) > 0 {
			for _, c := range e.Causes {
				walk(c)
			}
			return
		}
		out = append(out, fieldError(e))
	}
	walk(verr)
	return out
}

func pointer(location []string) string {
	if len(location) == 0 {
		return ""
	}
	parts := make([]string, len(location))
	for i, p := range location {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(p, "~", "~0"), "/", "~1")
	}
	return "/" + strings.Join(parts, "/")
}

func rat(r *big.Rat) string {
	if r == nil {
		return ""
	}
	f, _ := r.Float64()
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func fieldError(e *jsonschema.ValidationError) errcode.FieldError {
	path := e.ErrorKind.KeywordPath()
	keyword := ""
	if len(path) > 0 {
		keyword = path[len(path)-1]
	}
	f := errcode.FieldError{InstancePath: pointer(e.InstanceLocation), Keyword: keyword}
	p := map[string]string{}
	switch k := e.ErrorKind.(type) {
	case *kind.Required:
		// One missing property per error, on the object, like ajv.
		p["missingProperty"] = strings.Join(k.Missing, ", ")
	case *kind.Type:
		p["type"] = strings.Join(k.Want, ", ")
	case *kind.Enum:
		vals := make([]string, len(k.Want))
		for i, w := range k.Want {
			vals[i] = fmt.Sprint(w)
		}
		p["allowedValues"] = strings.Join(vals, ", ")
	case *kind.Format:
		p["format"] = k.Want
	case *kind.Pattern:
		p["pattern"] = k.Want
	case *kind.MinLength:
		p["limit"] = strconv.Itoa(k.Want)
	case *kind.MaxLength:
		p["limit"] = strconv.Itoa(k.Want)
	case *kind.MinItems:
		p["limit"] = strconv.Itoa(k.Want)
	case *kind.MaxItems:
		p["limit"] = strconv.Itoa(k.Want)
	case *kind.Minimum:
		p["limit"] = rat(k.Want)
	case *kind.Maximum:
		p["limit"] = rat(k.Want)
	case *kind.ExclusiveMinimum:
		p["limit"] = rat(k.Want)
	case *kind.ExclusiveMaximum:
		p["limit"] = rat(k.Want)
	case *kind.AdditionalProperties:
		p["additionalProperty"] = strings.Join(k.Properties, ", ")
	}
	if len(p) > 0 {
		f.Params = p
	}
	return f
}

// Secrets lists the secret fields of a schema ("format": "password"), top
// level, sections, repeated groups and conditional fields, as JSON pointers.
func Secrets(raw json.RawMessage) []string {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil
	}
	var out []string
	var walk func(s map[string]any, path string)
	walk = func(s map[string]any, path string) {
		props, _ := s["properties"].(map[string]any)
		for name, v := range props {
			field, _ := v.(map[string]any)
			if field["format"] == "password" {
				out = append(out, path+"/"+name)
			}
			if field["type"] == "object" {
				walk(field, path+"/"+name)
			}
			if items, _ := field["items"].(map[string]any); items != nil {
				if items["format"] == "password" {
					out = append(out, path+"/"+name+"/items")
				}
				walk(items, path+"/"+name+"/items")
			}
		}
		// The fields a condition adds (ADR 0051).
		branches, _ := s["allOf"].([]any)
		for _, b := range branches {
			branch, _ := b.(map[string]any)
			if then, _ := branch["then"].(map[string]any); then != nil {
				walk(then, path)
			}
		}
	}
	walk(root, "")
	sort.Strings(out)
	return out
}
