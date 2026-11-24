package schemaform

import (
	"encoding/json"
	"sort"
	"unicode/utf8"
)

// MaxPlaceholder is the longest placeholder a presentation hint may carry.
const MaxPlaceholder = 200

// Widgets a presentation hint may choose, by the fields they fit.
var uiWidgets = map[string]func(field map[string]any) bool{
	"textarea": func(f map[string]any) bool {
		return f["type"] == "string" && f["enum"] == nil && f["format"] == nil
	},
	"radio":  func(f map[string]any) bool { return f["enum"] != nil },
	"select": func(f map[string]any) bool { return f["enum"] != nil },
	"checkboxes": func(f map[string]any) bool {
		items, _ := f["items"].(map[string]any)
		return f["type"] == "array" && items != nil && items["enum"] != nil
	},
}

// CheckUI refuses presentation hints that do not fit their schema (ADR 0009:
// field order, widget, placeholder). The hints mirror the schema:
//
//	{"order": ["b", "a"], "fields": {
//	  "a": {"widget": "textarea", "placeholder": "…"},
//	  "s": {"order": […], "fields": {…}},    // a section
//	  "g": {"items": {"order": […], "fields": {…}}}}}  // a repeated group
//
// widget is one of textarea (free string), radio and select (enum),
// checkboxes (array of enum values); placeholder fits a free string or a
// number. Every name must be a field of the schema, or a field one of its
// conditions adds. An empty or null ui is valid. The schema must already be
// within the subset (CheckSubset).
func CheckUI(schema, ui json.RawMessage) error {
	if len(ui) == 0 || string(ui) == "null" {
		return nil
	}
	var root, hints map[string]any
	if err := json.Unmarshal(schema, &root); err != nil {
		return unsupported("", "json")
	}
	if err := json.Unmarshal(ui, &hints); err != nil {
		return unsupported("/ui", "json")
	}
	return checkObjectUI(root, hints, "/ui")
}

func checkObjectUI(schema, hints map[string]any, path string) error {
	if err := strictKeys(hints, path, "order", "fields"); err != nil {
		return err
	}
	props := fieldsOf(schema)
	if order, set := hints["order"]; set {
		list, ok := order.([]any)
		if !ok {
			return unsupported(path+"/order", "order")
		}
		seen := map[string]bool{}
		for _, item := range list {
			name, _ := item.(string)
			if _, exists := props[name]; !exists || seen[name] {
				return unsupported(path+"/order", "order")
			}
			seen[name] = true
		}
	}
	fields, set := hints["fields"]
	if !set {
		return nil
	}
	byName, ok := fields.(map[string]any)
	if !ok {
		return unsupported(path+"/fields", "fields")
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		at := path + "/fields/" + name
		field, exists := props[name].(map[string]any)
		hint, isObject := byName[name].(map[string]any)
		if !exists {
			return unsupported(at, "field")
		}
		if !isObject {
			return unsupported(at, "hint")
		}
		var err error
		items, _ := field["items"].(map[string]any)
		switch {
		case field["type"] == "object":
			err = checkObjectUI(field, hint, at)
		case items != nil && items["type"] == "object":
			err = checkGroupUI(items, hint, at)
		default:
			err = checkFieldUI(field, hint, at)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// fieldsOf lists the fields of an object, the ones its conditions add
// included (ADR 0051).
func fieldsOf(schema map[string]any) map[string]any {
	out := map[string]any{}
	props, _ := schema["properties"].(map[string]any)
	for name, f := range props {
		out[name] = f
	}
	branches, _ := schema["allOf"].([]any)
	for _, b := range branches {
		branch, _ := b.(map[string]any)
		then, _ := branch["then"].(map[string]any)
		added, _ := then["properties"].(map[string]any)
		for name, f := range added {
			out[name] = f
		}
	}
	return out
}

// checkGroupUI checks the hints of a repeated group: {"items": {"order",
// "fields"}}, the hints of each item.
func checkGroupUI(items, hint map[string]any, path string) error {
	if err := strictKeys(hint, path, "items"); err != nil {
		return err
	}
	each, set := hint["items"]
	if !set {
		return nil
	}
	h, ok := each.(map[string]any)
	if !ok {
		return unsupported(path+"/items", "hint")
	}
	return checkObjectUI(items, h, path+"/items")
}

func checkFieldUI(field, hint map[string]any, path string) error {
	if err := strictKeys(hint, path, "widget", "placeholder"); err != nil {
		return err
	}
	if w, set := hint["widget"]; set {
		name, _ := w.(string)
		fits, known := uiWidgets[name]
		if !known || !fits(field) {
			return unsupported(path, "widget")
		}
	}
	if p, set := hint["placeholder"]; set {
		text, isString := p.(string)
		free := field["enum"] == nil && field["format"] == nil &&
			(field["type"] == "string" || field["type"] == "number" || field["type"] == "integer")
		if !isString || !free || utf8.RuneCountInString(text) > MaxPlaceholder {
			return unsupported(path, "placeholder")
		}
	}
	return nil
}

func strictKeys(m map[string]any, path string, allowed ...string) error {
	ok := map[string]bool{}
	for _, k := range allowed {
		ok[k] = true
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !ok[k] {
			return unsupported(path, k)
		}
	}
	return nil
}
