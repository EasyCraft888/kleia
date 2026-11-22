package sandbox_test

import (
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/sandbox"
	"github.com/easycraft/kleia/internal/ports"
)

// The profile text is asserted on every OS: the deny rules are the control
// (ADR 0041), so a rule that grows back is caught on any CI runner.

var profileSpec = ports.SandboxSpec{
	Executable: "/opt/kleia/bin/llama-server",
	ModelPath:  "/Users/alice/Models/weights.gguf",
	ScratchDir: "/Users/alice/Library/Kleia/data/sandbox/run1",
}

const profileHome = "/Users/alice"

var quoted = regexp.MustCompile(`"([^"]*)"`)

// forms splits a profile into its top-level S-expressions, comments removed.
func forms(profile string) []string {
	var lines []string
	for _, l := range strings.Split(profile, "\n") {
		if i := strings.Index(l, ";"); i >= 0 {
			l = l[:i]
		}
		lines = append(lines, l)
	}
	var out []string
	depth, start := 0, -1
	text := strings.Join(lines, "\n")
	for i, r := range text {
		switch r {
		case '(':
			if depth == 0 {
				start = i
			}
			depth++
		case ')':
			depth--
			if depth == 0 && start >= 0 {
				out = append(out, text[start:i+1])
			}
		}
	}
	return out
}

// allowRules returns the allow rules whose operation starts with prefix.
func allowRules(profile, prefix string) []string {
	var out []string
	for _, f := range forms(profile) {
		fields := strings.Fields(strings.NewReplacer("(", " ", ")", " ").Replace(f))
		if len(fields) >= 2 && fields[0] == "allow" && strings.HasPrefix(fields[1], prefix) {
			out = append(out, f)
		}
	}
	return out
}

func TestProfileDeniesNetworkAndUserFiles(t *testing.T) {
	profile := sandbox.Profile(profileSpec)

	t.Run("default deny", func(t *testing.T) {
		found := false
		for _, f := range forms(profile) {
			if strings.Join(strings.Fields(f), " ") == "(deny default)" {
				found = true
			}
		}
		if !found {
			t.Errorf("no (deny default) rule:\n%s", profile)
		}
	})

	t.Run("no network but a unix socket bound in the scratch directory", func(t *testing.T) {
		for _, word := range []string{"iokit-open", "mach-lookup", "network-outbound", "network-inbound", "network*", "(allow network)", "remote", "ip", "tcp", "udp"} {
			for _, f := range forms(profile) {
				for _, tok := range strings.Fields(strings.NewReplacer("(", " ", ")", " ").Replace(f)) {
					if tok == word || (word != "ip" && strings.Contains(tok, word)) {
						t.Errorf("the profile mentions %q in %s", word, f)
					}
				}
			}
		}
		want := `(allow network-bind (local unix-socket (subpath "` + profileSpec.ScratchDir + `")))`
		found := 0
		for _, f := range forms(profile) {
			if !strings.Contains(f, "network") {
				continue
			}
			if strings.Join(strings.Fields(f), " ") != want {
				t.Errorf("a network rule other than the scratch unix-socket bind: %s", f)
			} else {
				found++
			}
		}
		if found != 1 {
			t.Errorf("want exactly one scratch-scoped network-bind, found %d:\n%s", found, profile)
		}
	})

	t.Run("the scratch directory is the only place to write", func(t *testing.T) {
		rules := allowRules(profile, "file-write")
		if len(rules) == 0 {
			t.Fatalf("no file-write allow: the process could not even create its socket:\n%s", profile)
		}
		for _, r := range rules {
			for _, m := range quoted.FindAllStringSubmatch(r, -1) {
				if m[1] != profileSpec.ScratchDir {
					t.Errorf("write allowed on %q in %s", m[1], r)
				}
			}
		}
	})

	t.Run("the executable and the weights are read as literal paths", func(t *testing.T) {
		reads := strings.Join(allowRules(profile, "file-read"), "\n")
		for _, p := range []string{profileSpec.Executable, profileSpec.ModelPath} {
			if !strings.Contains(reads, `(literal "`+p+`")`) {
				t.Errorf("no read allow for the literal path %s:\n%s", p, reads)
			}
		}
	})

	t.Run("the OS loader paths can be read", func(t *testing.T) {
		reads := strings.Join(allowRules(profile, "file-read"), "\n")
		for _, p := range []string{"/usr/lib", "/System"} {
			if !strings.Contains(reads, `"`+p) {
				t.Errorf("no read allow under %s:\n%s", p, reads)
			}
		}
	})

	t.Run("no read of the home or of a sibling of the weights", func(t *testing.T) {
		for _, r := range allowRules(profile, "file-read") {
			for _, m := range quoted.FindAllStringSubmatch(r, -1) {
				p := m[1]
				if p == profileSpec.Executable || p == profileSpec.ModelPath {
					continue
				}
				if p == path.Dir(profileSpec.ModelPath) {
					t.Errorf("the weights' folder is readable: %s", r)
				}
				literal := strings.Contains(r, `(literal "`+p+`")`)
				if !literal && (p == "/" || strings.HasPrefix(profileSpec.ModelPath, strings.TrimSuffix(p, "/")+"/") ||
					strings.HasPrefix(profileHome, strings.TrimSuffix(p, "/")+"/") || p == profileHome) {
					t.Errorf("%q covers the home or the weights' siblings: %s", p, r)
				}
				if strings.HasPrefix(p, profileHome+"/") {
					t.Errorf("a path under the home is readable: %s", r)
				}
			}
		}
	})

	t.Run("the weights and the executable are not writable", func(t *testing.T) {
		writes := strings.Join(allowRules(profile, "file-write"), "\n")
		for _, p := range []string{profileSpec.Executable, profileSpec.ModelPath, path.Dir(profileSpec.ModelPath)} {
			if strings.Contains(writes, p) {
				t.Errorf("%s is writable", p)
			}
		}
	})
}
