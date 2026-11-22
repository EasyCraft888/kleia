package yamlconfig

import "github.com/easycraft/kleia/internal/ports"

// incognitoFile holds the switches of the incognito mode (E15). A missing
// key is true: incognito disables the layer.
type incognitoFile struct {
	AuditLog *bool `yaml:"audit_log,omitempty"`
	History  *bool `yaml:"history,omitempty"`
	Logs     *bool `yaml:"logs,omitempty"`
}

// incognito reads the section; a missing section or key means enabled.
func (f *incognitoFile) incognito() ports.IncognitoSettings {
	out := ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}
	if f == nil {
		return out
	}
	if f.AuditLog != nil {
		out.AuditLog = *f.AuditLog
	}
	if f.History != nil {
		out.History = *f.History
	}
	if f.Logs != nil {
		out.Logs = *f.Logs
	}
	return out
}

// incognitoToFile writes only the switches turned off: the defaults write no
// section.
func incognitoToFile(s ports.IncognitoSettings) *incognitoFile {
	if s.AuditLog && s.History && s.Logs {
		return nil
	}
	f := &incognitoFile{AuditLog: &s.AuditLog, History: &s.History, Logs: &s.Logs}
	return f
}
