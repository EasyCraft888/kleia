package sandbox

import (
	"os"
	"path/filepath"

	"github.com/easycraft/kleia/internal/ports"
)

// The sandbox's hardening (ADR 0099): what a confined program may not do
// even inside the folders the user allowed. The lists are the reference
// the ADR and the user guide cite.

// PersistencePaths are the files and folders, relative to the home folder,
// through which a program could make something run later, outside the
// sandbox: the shells' startup files, the session's autostart, ssh's and
// git's own settings. The program may read them, never write them, create
// them or move them, even when an allowed folder contains them.
var PersistencePaths = []string{
	".zshrc", ".zprofile", ".zshenv", ".zlogin", ".zlogout",
	".bashrc", ".bash_profile", ".bash_login", ".bash_logout", ".profile",
	".config/fish",
	"Library/LaunchAgents", ".config/autostart", ".config/systemd/user",
	".ssh/config", ".gitconfig", ".config/git",
}

// GitPattern is, as a regular expression, the part of every repository
// that runs code when the user later uses git there: its .git itself, its
// config (aliases, core.fsmonitor, core.hooksPath) and its hooks. On macOS
// no program may write them, in any repository; so git init, git clone and
// git config fail in the sandbox. bubblewrap matches no pattern: on Linux
// this denial does not exist.
const GitPattern = `/\.git(/(config|hooks)(/|$)|$)`

// CredentialPaths are the credential stores, relative to the home folder,
// that a program may neither read nor write: the keychains, ssh's keys,
// the cloud and container tools' credentials, the password stores and the
// browsers' profiles (passwords, cookies).
var CredentialPaths = []string{
	"Library/Keychains",
	".ssh", ".aws", ".netrc", ".config/gh", ".docker/config.json", ".kube",
	".gnupg", ".local/share/keyrings", ".password-store",
	"Library/Cookies", "Library/Safari",
	"Library/Application Support/Google/Chrome", "Library/Application Support/Chromium",
	"Library/Application Support/Firefox", "Library/Application Support/BraveSoftware",
	"Library/Application Support/Microsoft Edge",
	".mozilla", ".config/google-chrome", ".config/chromium", ".config/BraveSoftware",
	".config/microsoft-edge",
}

// homeOf is the policy's home folder, by default the user's; "" when there
// is none.
func homeOf(policy ports.SandboxPolicy) string {
	if policy.Home != "" {
		return policy.Home
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// underHome are the relative paths in home; none without a home.
func underHome(home string, relative []string) []string {
	if home == "" {
		return nil
	}
	paths := make([]string, 0, len(relative))
	for _, path := range relative {
		paths = append(paths, filepath.Join(home, filepath.FromSlash(path)))
	}
	return paths
}
