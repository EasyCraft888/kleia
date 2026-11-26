package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// The fixture profile has core.go at 3 covered statements out of 4 (one block
// reported twice, as -coverpkg does), plus a generated file and a cmd/ file
// that must both be left out.
const fixture = "testdata/mod"

func TestRunPassesAtOrAboveMinimum(t *testing.T) {
	var out bytes.Buffer
	err := run([]string{"-root", fixture, "-profile", fixture + "/cover.out", "-min", "75"}, &out)
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "total: 75.0% (3/4 statements)") {
		t.Errorf("unexpected report:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "internal/core (3/4)") {
		t.Errorf("package line missing:\n%s", out.String())
	}
}

func TestRunFailsBelowMinimum(t *testing.T) {
	var out bytes.Buffer
	err := run([]string{"-root", fixture, "-profile", fixture + "/cover.out", "-min", "80"}, &out)
	if !errors.Is(err, errBelowMinimum) {
		t.Fatalf("want errBelowMinimum, got %v", err)
	}
}

func TestExcluded(t *testing.T) {
	cases := map[string]bool{
		"internal/domain/agent/agent.go":       false,
		"internal/domain/agent/agent_test.go":  true,
		"cmd/assistant/main.go":                true,
		"tools/covercheck/main.go":             true,
		"internal/acceptance/steps.go":         true,
		"internal/command/commandtest/fake.go": true,
		"internal/ports/llmtest/fake.go":       true,
		"internal/command/command.go":          false,
	}
	for path, want := range cases {
		if got := excluded(path); got != want {
			t.Errorf("excluded(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestEmptyCountsAreFullyCovered(t *testing.T) {
	if got := (counts{}).percent(); got != 100 {
		t.Errorf("percent of nothing = %v, want 100", got)
	}
}

// Profiles of unit tests and acceptance scenarios add up: a block covered in
// either is covered.
func TestRunMergesSeveralProfiles(t *testing.T) {
	var out bytes.Buffer
	profiles := fixture + "/cover.out," + fixture + "/acceptance.out"
	if err := run([]string{"-root", fixture, "-profile", profiles, "-min", "100"}, &out); err != nil {
		t.Fatalf("run: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "total: 100.0% (4/4 statements)") {
		t.Errorf("unexpected report:\n%s", out.String())
	}
}
