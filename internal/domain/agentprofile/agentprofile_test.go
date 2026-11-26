package agentprofile_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/errcode"
)

const valid = `---
name: research
description: Searches the web and your notes, then reports sourced findings.
tools: [websearch.search, notes.read]
model: openrouter/anthropic/claude-haiku
---
You are a research agent.
Cite every source.
`

func TestParseReadsAProfile(t *testing.T) {
	p, err := agentprofile.Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	want := agentprofile.Profile{
		Name:        "research",
		Description: "Searches the web and your notes, then reports sourced findings.",
		Prompt:      "You are a research agent.\nCite every source.",
		Tools:       []string{"websearch.search", "notes.read"},
		Model:       "openrouter/anthropic/claude-haiku",
	}
	if p.Name != want.Name || p.Description != want.Description || p.Prompt != want.Prompt ||
		!slices.Equal(p.Tools, want.Tools) || p.Model != want.Model {
		t.Errorf("parsed %+v, want %+v", p, want)
	}
}

func TestParseWithoutModelAndWithWindowsLineEnds(t *testing.T) {
	doc := strings.ReplaceAll("---\nname: summary\ndescription: Sums up.\ntools:\n  - files.read\n---\nSum it up.\n", "\n", "\r\n")
	p, err := agentprofile.Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if p.Model != "" || p.Prompt != "Sum it up." || !slices.Equal(p.Tools, []string{"files.read"}) {
		t.Errorf("parsed %+v", p)
	}
}

// profile writes a profile from its front matter and body.
func profile(front, body string) []byte { return []byte("---\n" + front + "---\n" + body) }

const front = "name: research\ndescription: Searches.\ntools: [notes.read]\n"

func TestParseRefusals(t *testing.T) {
	cases := []struct {
		name string
		doc  []byte
		code errcode.Code
		key  string
		val  string
	}{
		{"no front matter", []byte("You are a research agent."), errcode.AgentProfileInvalidFormat, "", ""},
		{"unclosed front matter", []byte("---\nname: research\n"), errcode.AgentProfileInvalidFormat, "", ""},
		{"not YAML", profile("name: [research\n", "Go."), errcode.AgentProfileInvalidFormat, "", ""},
		{"unknown key", profile(front+"color: blue\n", "Go."), errcode.AgentProfileInvalidFormat, "", ""},
		{"tools not a list", profile("name: research\ndescription: Searches.\ntools: {a: b}\n", "Go."), errcode.AgentProfileInvalidFormat, "", ""},
		{"blank tool", profile("name: research\ndescription: Searches.\ntools: [\" \"]\n", "Go."), errcode.AgentProfileInvalidFormat, "", ""},
		{"not UTF-8", append(profile(front, "Go."), 0xff), errcode.AgentProfileInvalidFormat, "", ""},
		{"empty front matter", []byte("---\n---\nGo."), errcode.AgentProfileInvalidFormat, "", ""},
		{"missing name", profile("description: Searches.\ntools: [notes.read]\n", "Go."), errcode.AgentProfileInvalidName, "name", ""},
		{"invalid name", profile("name: Research Agent\ndescription: Searches.\ntools: [notes.read]\n", "Go."), errcode.AgentProfileInvalidName, "name", "Research Agent"},
		{"name too long", profile("name: "+strings.Repeat("a", 33)+"\ndescription: Searches.\ntools: [notes.read]\n", "Go."), errcode.AgentProfileInvalidName, "name", strings.Repeat("a", 33)},
		{"missing description", profile("name: research\ntools: [notes.read]\n", "Go."), errcode.AgentProfileMissingDescription, "", ""},
		{"description too long", profile("name: research\ndescription: "+strings.Repeat("é", agentprofile.MaxDescription+1)+"\ntools: [notes.read]\n", "Go."), errcode.AgentProfileTooLong, "field", agentprofile.FieldDescription},
		{"missing prompt", profile(front, " \n\n"), errcode.AgentProfileMissingPrompt, "", ""},
		{"prompt too long", profile(front, strings.Repeat("é", agentprofile.MaxPrompt+1)), errcode.AgentProfileTooLong, "field", agentprofile.FieldPrompt},
		{"no tools", profile("name: research\ndescription: Searches.\ntools: []\n", "Go."), errcode.AgentProfileNoTools, "", ""},
		{"tools absent", profile("name: research\ndescription: Searches.\n", "Go."), errcode.AgentProfileNoTools, "", ""},
		{"model without provider", profile(front+"model: claude\n", "Go."), errcode.AgentProfileInvalidModel, "model", "claude"},
		{"model without name", profile(front+"model: anthropic/\n", "Go."), errcode.AgentProfileInvalidModel, "model", "anthropic/"},
		{"model with a blank", profile(front+"model: anthropic/claude haiku\n", "Go."), errcode.AgentProfileInvalidModel, "model", "anthropic/claude haiku"},
		{"file too large", profile(front, strings.Repeat("a", agentprofile.MaxSize)), errcode.AgentProfileTooLong, "field", agentprofile.FieldProfile},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := agentprofile.Parse(c.doc)
			assertCode(t, err, c.code, c.key, c.val)
		})
	}
}

func TestParseAcceptsTheLimits(t *testing.T) {
	doc := profile("name: "+strings.Repeat("a", 32)+"\ndescription: "+strings.Repeat("é", agentprofile.MaxDescription)+"\ntools: [notes.read]\n",
		strings.Repeat("é", agentprofile.MaxPrompt))
	if _, err := agentprofile.Parse(doc); err != nil {
		t.Errorf("a profile at the limits: %v", err)
	}
}

func TestValidate(t *testing.T) {
	p, err := agentprofile.Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	known := func(name string) bool { return name == "websearch.search" || name == "notes.read" }
	if err := agentprofile.Validate(p, known, []string{"core.delegate"}); err != nil {
		t.Errorf("a valid profile: %v", err)
	}
	if err := agentprofile.Validate(p, nil, nil); err != nil {
		t.Errorf("without a check of the tools: %v", err)
	}
	unknown := p
	unknown.Tools = []string{"notes.read", "files.shred"}
	assertCode(t, agentprofile.Validate(unknown, known, nil), errcode.AgentProfileUnknownTool, "tool", "files.shred")
	forbidden := p
	forbidden.Tools = []string{"notes.read", "core.delegate"}
	assertCode(t, agentprofile.Validate(forbidden, nil, []string{"core.delegate"}), errcode.AgentProfileForbiddenTool, "tool", "core.delegate")
	// A forbidden tool is refused as such, even when it is not known.
	assertCode(t, agentprofile.Validate(forbidden, known, []string{"core.delegate"}), errcode.AgentProfileForbiddenTool, "tool", "core.delegate")
	// What Parse checks, Validate checks again.
	broken := p
	broken.Name = "Research"
	assertCode(t, agentprofile.Validate(broken, known, nil), errcode.AgentProfileInvalidName, "name", "Research")
}

func assertCode(t *testing.T, err error, code errcode.Code, key, val string) {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok || coded.Code != code {
		t.Fatalf("error %v, want %s", err, code)
	}
	if key != "" && coded.Params[key] != val {
		t.Errorf("%s: params %v, want %s=%q", code, coded.Params, key, val)
	}
}

// Format writes what Parse reads back, a description YAML would misread
// and a prompt with a separator line included; no model, no model key.
func TestFormatRoundTrips(t *testing.T) {
	for _, p := range []agentprofile.Profile{
		{Name: "digest", Description: "Notes: the weekly digest, #1", Tools: []string{"notes.read"}, Prompt: "Line one.\n---\nLine two."},
		{Name: "research", Description: "Searches.", Tools: []string{"web.search", "notes.read"}, Model: "openai/gpt", Prompt: "Go."},
	} {
		content, err := agentprofile.Format(p)
		if err != nil {
			t.Fatal(err)
		}
		got, err := agentprofile.Parse(content)
		if err != nil {
			t.Fatalf("%s does not parse back: %v\n%s", p.Name, err, content)
		}
		if got.Name != p.Name || got.Description != p.Description || got.Prompt != p.Prompt ||
			got.Model != p.Model || !slices.Equal(got.Tools, p.Tools) {
			t.Errorf("%+v reads back as %+v", p, got)
		}
		if p.Model == "" && strings.Contains(string(content), "model:") {
			t.Errorf("a profile without model writes one:\n%s", content)
		}
	}
}
