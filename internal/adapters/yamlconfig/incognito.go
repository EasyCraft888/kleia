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
func (incognito *incognitoFile) incognito() ports.IncognitoSettings {
	out := ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}
	if incognito == nil {
		return out
	}
	if incognito.AuditLog != nil {
		out.AuditLog = *incognito.AuditLog
	}
	if incognito.History != nil {
		out.History = *incognito.History
	}
	if incognito.Logs != nil {
		out.Logs = *incognito.Logs
	}
	return out
}

// incognitoToFile writes only the switches turned off: the defaults write no
// section.
func incognitoToFile(settings ports.IncognitoSettings) *incognitoFile {
	if settings.AuditLog && settings.History && settings.Logs {
		return nil
	}
	incognito := &incognitoFile{AuditLog: &settings.AuditLog, History: &settings.History, Logs: &settings.Logs}
	return incognito
}
