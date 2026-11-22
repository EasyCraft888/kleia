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
	// SettingsInvalidURL: a provider address is not an http or https URL.
	SettingsInvalidURL Code = "settings.invalid_url"
	// SettingsUnknownProvider: the provider {id} is not configured.
	SettingsUnknownProvider Code = "settings.unknown_provider"
	// SettingsUnknownModule: the module {id} does not exist.
	SettingsUnknownModule Code = "settings.unknown_module"
	// SettingsKeychainUnavailable: the system keychain refused the secret.
	SettingsKeychainUnavailable Code = "settings.keychain_unavailable"
	// SettingsInvalidConfig: a module or plugin configuration does not match
	// its schema; the errors are per field.
	SettingsInvalidConfig Code = "settings.invalid_config"
	// SettingsAccountIDInvalid: the account name {id} holds something other
	// than lowercase letters, digits and "_" (ADR 0012).
	SettingsAccountIDInvalid Code = "settings.account_id_invalid"
	// SettingsAccountIDTooLong: the account name {id} is longer than {max}
	// characters.
	SettingsAccountIDTooLong Code = "settings.account_id_too_long"
	// SettingsAccountExists: an account named {id} already exists.
	SettingsAccountExists Code = "settings.account_exists"
	// SettingsUnknownAccount: the module {module} has no account {id}.
	SettingsUnknownAccount Code = "settings.unknown_account"
	// SettingsUnknownAccountKind: the account kind {kind} does not exist.
	SettingsUnknownAccountKind Code = "settings.unknown_account_kind"
	// SettingsAccountTestUnsupported: the accounts of the module {module}
	// have no connection test.
	SettingsAccountTestUnsupported Code = "settings.account_test_unsupported"
	// FormUnsupportedSchema: the schema {path} uses {keyword}, outside the
	// supported subset of generated forms (ADR 0009).
	FormUnsupportedSchema Code = "form.unsupported_schema"
	// QuestionNotFound: the question {id} is no longer pending.
	QuestionNotFound Code = "question.not_found"
	// QuestionInvalidAnswer: the answer does not match the question's
	// schema; the errors are per field.
	QuestionInvalidAnswer Code = "question.invalid_answer"
	// ToolFailed: the tool failed while running.
	ToolFailed Code = "tool.failed"
	// ToolTimeout: the tool did not answer in time.
	ToolTimeout Code = "tool.timeout"
	// ToolUnknown: the model asked for a tool that does not exist.
	ToolUnknown Code = "tool.unknown"
	// CostsInvalidMonth: the month {month} is not written YYYY-MM.
	CostsInvalidMonth Code = "costs.invalid_month"
	// EmailNoAccount: no enabled email account is configured.
	EmailNoAccount Code = "email.no_account"
	// EmailUnknownAccount: the account {account} is not an enabled account.
	EmailUnknownAccount Code = "email.unknown_account"
	// EmailUnreachable: the mail server of {account} does not answer.
	EmailUnreachable Code = "email.unreachable"
	// EmailAuthFailed: the mail server of {account} refused the credentials.
	EmailAuthFailed Code = "email.auth_failed"
	// EmailTLS: the secure connection to the mail server of {account} failed.
	EmailTLS Code = "email.tls"
	// EmailMessageNotFound: the message no longer exists on the server.
	EmailMessageNotFound Code = "email.message_not_found"
	// EmailInvalidMessageID: the message id is malformed.
	EmailInvalidMessageID Code = "email.invalid_message_id"
	// EmailSignInDenied: the sign-in of {account} was refused, or did not
	// grant the reading of the mail (ADR 0020).
	EmailSignInDenied Code = "email.sign_in_denied"
	// EmailSignInTimeout: the sign-in of {account} did not complete in time.
	EmailSignInTimeout Code = "email.sign_in_timeout"
	// EmailSendNotGranted: {account} was not granted sending.
	EmailSendNotGranted Code = "email.send_not_granted"
	// EmailAutomationDenied: the system does not allow Kleia to control the
	// mail app of {account} (ADR 0022).
	EmailAutomationDenied Code = "email.automation_denied"
	// EmailAppUnavailable: the mail app of {account} is not available on
	// this computer.
	EmailAppUnavailable Code = "email.app_unavailable"
	// EmailAppAccountMissing: the mail app no longer holds the account
	// behind {account}.
	EmailAppAccountMissing Code = "email.app_account_missing"
	// SettingsSignInRequired: the account {id} must be signed in from its
	// form before it is saved (ADR 0021).
	SettingsSignInRequired Code = "settings.sign_in_required"
)

// Catalogue returns every code, sorted.
func Catalogue() []Code {
	codes := []Code{
		Internal, Cancelled, AgentTurnLimit, AgentBusy, ModelFailed, ModelNotConfigured,
		ConversationNotFound, SettingsInvalid, SettingsUnsupportedLanguage,
		CommandInvalidArguments, ApprovalNotFound, ToolFailed, ToolTimeout, ToolUnknown,
		SettingsInvalidPattern, SettingsInvalidBudget, SettingsInvalidFolder, SettingsInvalidURL, SettingsUnknownProvider,
		SettingsKeychainUnavailable, SettingsUnknownModule, SettingsInvalidConfig, FormUnsupportedSchema,
		SettingsAccountIDInvalid, SettingsAccountIDTooLong, SettingsAccountExists, SettingsUnknownAccount,
		SettingsUnknownAccountKind, SettingsAccountTestUnsupported, SettingsSignInRequired,
		QuestionNotFound, QuestionInvalidAnswer, CostsInvalidMonth,
		EmailNoAccount, EmailUnknownAccount, EmailUnreachable, EmailAuthFailed, EmailTLS,
		EmailMessageNotFound, EmailInvalidMessageID, EmailSignInDenied, EmailSignInTimeout, EmailSendNotGranted,
		EmailAutomationDenied, EmailAppUnavailable, EmailAppAccountMissing,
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
	// Fields are the per-field errors of a form (JSON Schema validation).
	Fields []FieldError
	cause  error
}

// FieldError is the error of one field, as ajv reports it: the frontend
// shows it under the field from the locale key form.error.<keyword>.
type FieldError struct {
	// InstancePath is a JSON pointer to the field ("/retention"; "" for the
	// object itself).
	InstancePath string `json:"instancePath"`
	// Keyword is the JSON Schema keyword that failed (required, minimum…).
	Keyword string `json:"keyword"`
	// Params are the keyword's parameters (limit, missingProperty…).
	Params map[string]string `json:"params,omitempty"`
}

// WithFields attaches per-field errors.
func (e *Error) WithFields(fields []FieldError) *Error {
	e.Fields = fields
	return e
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
	if len(e.Params) == 0 && len(e.Fields) == 0 {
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
	for _, f := range e.Fields {
		b.WriteString(" [" + f.InstancePath + " " + f.Keyword)
		fk := make([]string, 0, len(f.Params))
		for k := range f.Params {
			fk = append(fk, k)
		}
		sort.Strings(fk)
		for _, k := range fk {
			b.WriteString(" " + k + "=" + f.Params[k])
		}
		b.WriteString("]")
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
