package yamlconfig

import "github.com/easycraft/kleia/internal/ports"

// lockFile is the lock section (ADR 0042): only the decline. The passphrase
// and the factors live in the keychain, never in this file.
type lockFile struct {
	Declined bool `yaml:"declined,omitempty"`
}

// lock reads the section; a missing section means not declined.
func (f *lockFile) lock() ports.LockSettings {
	if f == nil {
		return ports.LockSettings{}
	}
	return ports.LockSettings{Declined: f.Declined}
}

// lockToFile writes the section only when the lock is declined.
func lockToFile(s ports.LockSettings) *lockFile {
	if !s.Declined {
		return nil
	}
	return &lockFile{Declined: true}
}
