package sandbox_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/sandbox"
	"github.com/easycraft/kleia/internal/ports"
)

func TestProfileDeniesByDefault(t *testing.T) {
	profile := sandbox.Profile(ports.SandboxPolicy{Writable: []string{"/work"}, Temp: "/temporary"})
	if !strings.HasPrefix(profile, "(version 1)\n(deny default)\n") || strings.Contains(profile, "(allow default)") {
		t.Fatalf("the profile does not deny by default:\n%s", profile)
	}
	for _, want := range []string{
		`(allow file-write* (subpath "/work"))`,
		`(allow file-write* (subpath "/temporary"))`,
		`(allow file-write* file-ioctl (subpath "/dev"))`,
		`(allow network-outbound (remote unix-socket (subpath "/temporary")))`,
		`(global-name "com.apple.system.opendirectoryd.libinfo")`,
	} {
		if !strings.Contains(profile, want) {
			t.Errorf("the profile lacks %s:\n%s", want, profile)
		}
	}
	for _, unwanted := range []string{"(remote ip)", "dnssd", "mDNSResponder", "trustd", "network*", "SecurityServer"} {
		if strings.Contains(profile, unwanted) {
			t.Errorf("network off, yet the profile allows %s:\n%s", unwanted, profile)
		}
	}
}

func TestProfileWithTheNetwork(t *testing.T) {
	profile := sandbox.Profile(ports.SandboxPolicy{Writable: []string{"/work"}, Network: true})
	for _, want := range []string{
		"(allow network-outbound (remote ip))",
		`(global-name "com.apple.dnssd.service")`,
		`(remote unix-socket (path-literal "/private/var/run/mDNSResponder"))`,
	} {
		if !strings.Contains(profile, want) {
			t.Errorf("the profile lacks %s:\n%s", want, profile)
		}
	}
	if strings.Contains(profile, "network*") || strings.Contains(profile, "(remote unix-socket (subpath") {
		t.Errorf("the network setting opens local sockets:\n%s", profile)
	}
}

func TestProfileHidesTheProtectedZonesLast(t *testing.T) {
	zone := `/work/a "quoted" \ zone`
	profile := sandbox.Profile(ports.SandboxPolicy{Writable: []string{"/work"}, Hidden: []string{zone}})
	denial := `(deny file-read* file-write* (subpath "/work/a \"quoted\" \\ zone"))`
	allowance := `(allow file-write* (subpath "/work"))`
	if !strings.Contains(profile, denial) || strings.Index(profile, denial) < strings.Index(profile, allowance) {
		t.Fatalf("the protected zone is not denied after the allowed folder:\n%s", profile)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}
	keychains := `(deny file-read* file-write* (subpath "` + filepath.Join(home, "Library", "Keychains") + `"))`
	if !strings.Contains(profile, keychains) {
		t.Fatalf("the keychains are readable:\n%s", profile)
	}
}

func TestProfileNamesTheRealPaths(t *testing.T) {
	target := resolved(t)
	link := filepath.Join(resolved(t), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	profile := sandbox.Profile(ports.SandboxPolicy{Writable: []string{link}, Hidden: []string{link}})
	for _, path := range []string{link, target} {
		if !strings.Contains(profile, `(allow file-write* (subpath "`+path+`"))`) ||
			!strings.Contains(profile, `(deny file-read* file-write* (subpath "`+path+`"))`) {
			t.Errorf("the profile lacks %s:\n%s", path, profile)
		}
	}
}

// position is the index of the option sequence in arguments, or -1.
func position(arguments []string, sequence ...string) int {
	for index := range arguments {
		if index+len(sequence) <= len(arguments) && slices.Equal(arguments[index:index+len(sequence)], sequence) {
			return index
		}
	}
	return -1
}

func TestBwrapArgsDenyByDefault(t *testing.T) {
	zone, file := resolved(t), filepath.Join(resolved(t), "secrets.yaml")
	if err := os.WriteFile(file, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	policy := ports.SandboxPolicy{Writable: []string{"/w"}, Temp: "/t", Hidden: []string{zone, file, "/missing"}}
	arguments := sandbox.BwrapArgs(policy, "/w")
	for _, want := range [][]string{
		{"--unshare-all"}, {"--die-with-parent"}, {"--new-session"},
		{"--tmpfs", "/run"}, {"--tmpfs", "/tmp"},
		{"--bind", "/w", "/w"}, {"--bind", "/t", "/t"}, {"--chdir", "/w"},
		{"--tmpfs", zone}, {"--ro-bind", "/dev/null", file},
	} {
		if position(arguments, want...) < 0 {
			t.Errorf("%v lacks %v", arguments, want)
		}
	}
	if slices.Contains(arguments, "--share-net") || slices.Contains(arguments, "/missing") {
		t.Errorf("%v shares the network or names a missing zone", arguments)
	}
	if position(arguments, "--tmpfs", "/run") > position(arguments, "--bind", "/w", "/w") ||
		position(arguments, "--bind", "/w", "/w") > position(arguments, "--tmpfs", zone) {
		t.Errorf("%v: the mounts are out of order", arguments)
	}
	if info, err := os.Lstat("/var/run"); err == nil && info.IsDir() && position(arguments, "--tmpfs", "/var/run") < 0 {
		t.Errorf("%v leaves /var/run", arguments)
	}
}

func TestBwrapArgsWithTheNetwork(t *testing.T) {
	if !slices.Contains(sandbox.BwrapArgs(ports.SandboxPolicy{Network: true}, ""), "--share-net") {
		t.Fatal("the network is not shared")
	}
}
