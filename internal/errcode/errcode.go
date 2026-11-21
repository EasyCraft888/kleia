// Package errcode is the catalogue of error codes that cross the Wails
// boundary. The backend never sends human text to the interface: it sends a
// stable code and its parameters, and the frontend maps the code to a locale
// key (errors.<code>) in every shipped language.
package errcode

import (
	"errors"
	"sort"
	"strings"
)

// Code is a stable error code, e.g. "command.invalid_arguments". A code is
// never renamed once shipped: the frontend and the locales depend on it.
type Code string

// The catalogue. Each code has a translation errors.<code> in every locale
// of the frontend (checked by TestCatalogueIsTranslated).
const (
	// Internal is an unexpected error, logged with its details.
	Internal Code = "internal"
	// Cancelled: the user stopped the operation.
	Cancelled Code = "cancelled"
	// AgentTurnLimit: the model did not give a final answer after {max} calls.
	AgentTurnLimit Code = "agent.turn_limit"
	// AgentBusy: the conversation is already processing a message.
	AgentBusy Code = "agent.busy"
	// ModelFailed: the model provider returned an error.
	ModelFailed Code = "model.failed"
	// ModelNotConfigured: no provider or model is configured.
	ModelNotConfigured Code = "model.not_configured"
	// ConversationNotFound: the conversation {id} does not exist.
	ConversationNotFound Code = "conversation.not_found"
	// SettingsInvalid: the settings could not be saved, they are invalid.
	SettingsInvalid Code = "settings.invalid"
	// SettingsUnsupportedLanguage: the language {language} is not shipped.
	SettingsUnsupportedLanguage Code = "settings.unsupported_language"
	// CommandInvalidArguments: tool arguments do not match the schema.
	CommandInvalidArguments Code = "command.invalid_arguments"
	// ApprovalNotFound: the validation {id} is no longer pending.
	ApprovalNotFound Code = "approval.not_found"
	// SettingsInvalidPattern: the permission pattern {pattern} is invalid.
	SettingsInvalidPattern Code = "settings.invalid_pattern"
	// SettingsInvalidBudget: the budget must be a positive amount.
	SettingsInvalidBudget Code = "settings.invalid_budget"
	// SettingsInvalidFolder: an allowed folder is empty.
	SettingsInvalidFolder Code = "settings.invalid_folder"
	// SettingsUnknownProvider: the provider {id} is not configured.
	SettingsUnknownProvider Code = "settings.unknown_provider"
	// SettingsKeychainUnavailable: the system keychain refused the secret.
	SettingsKeychainUnavailable Code = "settings.keychain_unavailable"
	// ToolFailed: the tool failed while running.
	ToolFailed Code = "tool.failed"
	// ToolTimeout: the tool did not answer in time.
	ToolTimeout Code = "tool.timeout"
	// ToolUnknown: the model asked for a tool that does not exist.
	ToolUnknown Code = "tool.unknown"
	// CostsInvalidMonth: the month {month} is not written YYYY-MM.
	CostsInvalidMonth Code = "costs.invalid_month"
)

// Catalogue returns every code, sorted.
func Catalogue() []Code {
	codes := []Code{
		Internal, Cancelled, AgentTurnLimit, AgentBusy, ModelFailed, ModelNotConfigured,
		ConversationNotFound, SettingsInvalid, SettingsUnsupportedLanguage,
		CommandInvalidArguments, ApprovalNotFound, ToolFailed, ToolTimeout, ToolUnknown,
		SettingsInvalidPattern, SettingsInvalidBudget, SettingsInvalidFolder, SettingsUnknownProvider,
		SettingsKeychainUnavailable, CostsInvalidMonth,
	}
	sort.Slice(codes, func(i, j int) bool { return codes[i] < codes[j] })
	return codes
}

// Error is an error with a code and its parameters. Error() returns the code
// and parameters only, never a sentence: it is what reaches the interface.
// The underlying cause, if any, stays on the Go side (logs, journal).
type Error struct {
	Code   Code
	Params map[string]string
	cause  error
}

// New creates an error with a code and its parameters (key, value pairs).
func New(code Code, params ...string) *Error {
	return &Error{Code: code, Params: pairs(params)}
}

// Wrap attaches a code to an underlying error.
func Wrap(code Code, cause error, params ...string) *Error {
	return &Error{Code: code, Params: pairs(params), cause: cause}
}

func pairs(kv []string) map[string]string {
	if len(kv) == 0 {
		return nil
	}
	out := make(map[string]string, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

func (e *Error) Error() string {
	if len(e.Params) == 0 {
		return string(e.Code)
	}
	keys := make([]string, 0, len(e.Params))
	for k := range e.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(string(e.Code))
	for _, k := range keys {
		b.WriteString(" " + k + "=" + e.Params[k])
	}
	return b.String()
}

// Unwrap returns the underlying cause.
func (e *Error) Unwrap() error { return e.cause }

// Cause returns the underlying error, for logs only.
func (e *Error) Cause() error { return e.cause }

// As returns the coded error in err's chain, if any.
func As(err error) (*Error, bool) {
	var coded *Error
	if errors.As(err, &coded) {
		return coded, true
	}
	return nil, false
}
