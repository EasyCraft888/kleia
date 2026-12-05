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
	// AgentNotResumable: the conversation has no failed turn to resume
	// (ADR 0089).
	AgentNotResumable Code = "agent.not_resumable"
	// AgentToolsUnavailable is a notice, not a failure: the model {model}
	// cannot use tools, and answers without them (F1-8).
	AgentToolsUnavailable Code = "agent.tools_unavailable"
	// SubagentLimitReached: {max} sub-agents already work in the
	// conversation; another starts once one ended (E37-3).
	SubagentLimitReached Code = "subagent.limit_reached"
	// SubagentStopped: the assistant stopped the sub-agent.
	SubagentStopped Code = "subagent.stopped"
	// SubagentStoppedAnswerEnded: the sub-agent was still working when the
	// answer ended (or was cancelled): it was stopped.
	SubagentStoppedAnswerEnded Code = "subagent.stopped_answer_ended"
	// SubagentCancelledByUser: the user cancelled the sub-agent from its
	// block (E37-4).
	SubagentCancelledByUser Code = "subagent.cancelled_by_user"
	// SubagentUnknownAgent: the agent {agent} is not in the catalog of
	// agents (E39-1).
	SubagentUnknownAgent Code = "subagent.unknown_agent"
	// SubagentAgentUnavailable: none of the tools of the agent {agent} is
	// available now (their modules are disabled).
	SubagentAgentUnavailable Code = "subagent.agent_unavailable"
	// SubagentAgentDisabled: the user turned the agent {agent} off in
	// Settings › Sub-agents (E39-2).
	SubagentAgentDisabled Code = "subagent.agent_disabled"
	// SubagentDraftFailed: the model's answer to "Write with help" is not
	// an agent (E39-4).
	SubagentDraftFailed Code = "subagent.draft_failed"

	// AgentProfileInvalidFormat: the profile is not a YAML front matter of
	// the known keys followed by a prompt (E39-1, ADR 0063).
	AgentProfileInvalidFormat Code = "agent_profile.invalid_format"
	// AgentProfileInvalidName: {name} is not a valid agent name.
	AgentProfileInvalidName Code = "agent_profile.invalid_name"
	// AgentProfileMissingDescription: the profile has no description.
	AgentProfileMissingDescription Code = "agent_profile.missing_description"
	// AgentProfileMissingPrompt: the profile has no prompt.
	AgentProfileMissingPrompt Code = "agent_profile.missing_prompt"
	// AgentProfileNoTools: the profile lists no tool.
	AgentProfileNoTools Code = "agent_profile.no_tools"
	// AgentProfileUnknownTool: the tool {tool} does not exist.
	AgentProfileUnknownTool Code = "agent_profile.unknown_tool"
	// AgentProfileForbiddenTool: the tool {tool} is never given to a
	// sub-agent.
	AgentProfileForbiddenTool Code = "agent_profile.forbidden_tool"
	// AgentProfileInvalidModel: {model} is not "<provider>/<model>".
	AgentProfileInvalidModel Code = "agent_profile.invalid_model"
	// AgentProfileTooLong: the {field} (description, prompt or the whole
	// profile) is longer than {max}.
	AgentProfileTooLong Code = "agent_profile.too_long"
	// AgentProfileDuplicateName: an agent named {name} already exists, a
	// standard agent or one of the user's (E39-3).
	AgentProfileDuplicateName Code = "agent_profile.duplicate_name"
	// AgentProfileNotFound: the user has no agent named {name} (E39-3).
	AgentProfileNotFound Code = "agent_profile.not_found"
	// ModelFailed: the model provider returned an error.
	ModelFailed Code = "model.failed"
	// ModelUnauthorized: the provider {provider} refused the API key, or no
	// key is saved (F1-2).
	ModelUnauthorized Code = "model.unauthorized"
	// ModelUnreachable: the provider {provider} could not be reached (F1-2);
	// {reason} is "timeout" when the provider sent nothing in time (F1-3).
	ModelUnreachable Code = "model.unreachable"
	// ModelRateLimited: the provider {provider} limits requests; it asked to
	// wait {retry_after} seconds, when it said how long (F1-2).
	ModelRateLimited Code = "model.rate_limited"
	// ModelContextTooLong: the conversation is too long for the model of the
	// provider {provider} (F1-2).
	ModelContextTooLong Code = "model.context_too_long"
	// ModelNotFound: the provider {provider} does not know the model, or its
	// address is wrong (F1-2).
	ModelNotFound Code = "model.not_found"
	// ModelNotConfigured: no provider or model is configured.
	ModelNotConfigured Code = "model.not_configured"
	// ConversationNotFound: the conversation {id} does not exist.
	ConversationNotFound Code = "conversation.not_found"
	// ConversationExportRefused: the user's permission rules do not allow
	// writing the exported conversation {name} (F1-9).
	ConversationExportRefused Code = "conversation.export_refused"
	// ConversationExportFailed: the exported conversation {name} could not
	// be written (F1-9).
	ConversationExportFailed Code = "conversation.export_failed"
	// SettingsInvalid: the settings could not be saved, they are invalid.
	SettingsInvalid Code = "settings.invalid"
	// SettingsUnsupportedLanguage: the language {language} is not shipped.
	SettingsUnsupportedLanguage Code = "settings.unsupported_language"
	// CommandInvalidArguments: tool arguments do not match the schema.
	CommandInvalidArguments Code = "command.invalid_arguments"
	// CommandConversationSettingsUnavailable: the rules of the conversation
	// could not be read, the call is refused (ADR 0069).
	CommandConversationSettingsUnavailable Code = "command.conversation_settings_unavailable"
	// CommandGrantUnsaved: the permission the user granted could not be
	// saved in the conversation's settings; it was not granted (ADR 0079).
	CommandGrantUnsaved Code = "command.grant_unsaved"
	// CommandChangedWhileWaiting: what a confirmed call rested on changed
	// while its confirmation waited (the file was saved): nothing was run
	// (ADR 0005, ADR 0088).
	CommandChangedWhileWaiting Code = "command.changed_while_waiting"
	// SettingsAboveCeiling: the conversation rule {pattern} would make the
	// tool {tool} looser than the user's rules (ADR 0069).
	SettingsAboveCeiling Code = "settings.above_ceiling"
	// ApprovalNotFound: the validation {id} is no longer pending.
	ApprovalNotFound Code = "approval.not_found"
	// SettingsInvalidPattern: the permission pattern {pattern} is invalid.
	SettingsInvalidPattern Code = "settings.invalid_pattern"
	// SettingsInvalidConstraint: the constraints of the rule {pattern} are
	// invalid, for the {kind} (folders, accounts, recipients, domains,
	// outside, level: constraints on a forbidden rule, empty: no constraint
	// given) (ADR 0079).
	SettingsInvalidConstraint Code = "settings.invalid_constraint"
	// PermissionsDomainPublicSuffix: {domain} is a public suffix (com,
	// co.uk, github.io), never a domain a rule may allow (ADR 0079, F7-12).
	PermissionsDomainPublicSuffix Code = "permissions.domain_public_suffix"
	// SettingsInvalidGrant: the dedicated grant of {tool} is invalid: not an
	// exact tool name, given twice, or with empty or relative constraints
	// (ADR 0079).
	SettingsInvalidGrant Code = "settings.invalid_grant"
	// SettingsChangePending: a change of the configuration file made outside
	// Kleia waits for the user's approval; nothing is saved meanwhile.
	SettingsChangePending Code = "settings.change_pending"
	// SettingsInvalidBudget: the budget must be a positive amount.
	SettingsInvalidBudget Code = "settings.invalid_budget"
	// SettingsInvalidSubAgents: the number of sub-agents at once must be
	// between 1 and {max}.
	SettingsInvalidSubAgents Code = "settings.invalid_subagents"
	// SettingsInvalidFolder: an allowed folder is empty.
	SettingsInvalidFolder Code = "settings.invalid_folder"
	// SettingsTemplateOutsideFolders: the presentation template {path} is
	// outside the allowed folders (F7-10).
	SettingsTemplateOutsideFolders Code = "settings.template_outside_folders"
	// SettingsTemplateNotPresentation: the presentation template {path} is
	// not a .pptx or .potx file (F7-10).
	SettingsTemplateNotPresentation Code = "settings.template_not_presentation"
	// SettingsInvalidURL: a provider address is not an http or https URL.
	SettingsInvalidURL Code = "settings.invalid_url"
	// SettingsUnknownProvider: the provider {id} is not configured.
	SettingsUnknownProvider Code = "settings.unknown_provider"
	// SettingsProviderUnreachable: the server of the provider {id} did not
	// answer when its models were listed.
	SettingsProviderUnreachable Code = "settings.provider_unreachable"
	// SettingsProviderUnauthorized: the provider {id} refused the API key
	// when its models were listed.
	SettingsProviderUnauthorized Code = "settings.provider_unauthorized"
	// SettingsProviderKeyMissing: the provider {id} needs an API key before
	// its models can be listed.
	SettingsProviderKeyMissing Code = "settings.provider_key_missing"
	// SettingsProviderUnsupported: the provider {id} cannot serve the
	// capability {capability} (not an OpenAI-compatible provider, no
	// address, or a server without the endpoint).
	SettingsProviderUnsupported Code = "settings.provider_unsupported"
	// SettingsConsentRequired: the recordings would leave the computer for
	// the provider {id} with no consent given for its address (E38-3).
	SettingsConsentRequired Code = "settings.consent_required"
	// SettingsUnknownModule: the module {id} does not exist.
	SettingsUnknownModule Code = "settings.unknown_module"
	// SettingsKeychainUnavailable: the system keychain refused the secret.
	SettingsKeychainUnavailable Code = "settings.keychain_unavailable"
	// SettingsInsecureTransport: the key of {id} would travel over plain
	// http to another computer; it goes over https, or http to loopback
	// only (ADR 0084).
	SettingsInsecureTransport Code = "settings.insecure_transport"
	// SettingsToolkitOutdated: the toolkit gateway {id} serves the API
	// revision {found}, below the revision {required} this Kleia needs
	// (ADR 0084).
	SettingsToolkitOutdated Code = "settings.toolkit_outdated"
	// SettingsInvalidConfig: a module configuration does not match
	// its schema; the errors are per field.
	SettingsInvalidConfig Code = "settings.invalid_config"
	// SettingsAccountIDInvalid: the account name {id} holds something other
	// than lowercase letters, digits and "_" (ADR 0019).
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

	// Code execution (ADR 0087).

	// CodeTimeout: the code ran longer than {seconds} s and was stopped.
	CodeTimeout Code = "code.timeout"
	// CodeMemory: the code needed more than the {mib} MiB the interpreter
	// may use.
	CodeMemory Code = "code.memory"
	// CodeOutputLimit: the code printed more than {kib} KiB and was stopped.
	CodeOutputLimit Code = "code.output_limit"
	// CodeRunsExhausted: the {max} code runs of this message were used.
	CodeRunsExhausted Code = "code.runs_exhausted"
	// CodeEngineUnavailable: the code engine could not start on this
	// computer.
	CodeEngineUnavailable Code = "code.engine_unavailable"
	// CodeRunNotFound: the code run {id} is no longer waiting for the engine.
	CodeRunNotFound Code = "code.run_not_found"
	// CodeInputTooLarge: the input {name} is over the {mib} MiB a run may
	// read, alone or with the other inputs.
	CodeInputTooLarge Code = "code.input_too_large"
	// CodeOutputTooLarge: the files the code wrote weigh more than the
	// {mib} MiB a run may return.
	CodeOutputTooLarge Code = "code.output_too_large"
	// CodeStagedNotFound: no file of a run of this conversation is held
	// under {handle}.
	CodeStagedNotFound Code = "code.staged_not_found"

	// Artifacts (ADR 0088).

	// ArtifactExternalReference: the page loads {reference} from the
	// network; nothing was written.
	ArtifactExternalReference Code = "artifact.external_reference"
	// ArtifactUnsupportedKind: the tool cannot write a file named {name}
	// (only web pages, .html or .htm); nothing was written.
	ArtifactUnsupportedKind Code = "artifact.unsupported_kind"
	// ArtifactPassageNotFound: the passage to replace is not in the page;
	// nothing was changed.
	ArtifactPassageNotFound Code = "artifact.passage_not_found"
	// ArtifactPassageAmbiguous: the passage to replace is in the page
	// {count} times; nothing was changed.
	ArtifactPassageAmbiguous Code = "artifact.passage_ambiguous"
	// ArtifactFileMissing: the artifact's file is no longer there; nothing
	// was changed.
	ArtifactFileMissing Code = "artifact.file_missing"
	// ArtifactNotFound: no record has this id or this path; nothing was
	// changed.
	ArtifactNotFound Code = "artifact.not_found"
	// ArtifactSlideFreeShape: the slide {slide} holds the shape {shape},
	// which fills no placeholder of its layout; nothing was written.
	ArtifactSlideFreeShape Code = "artifact.slide_free_shape"
	// ArtifactSlideMovedPlaceholder: the slide {slide} moves or resizes the
	// placeholder {placeholder}; nothing was written.
	ArtifactSlideMovedPlaceholder Code = "artifact.slide_moved_placeholder"
	// ArtifactSlideTextShrunk: the slide {slide} shrinks the text of the
	// placeholder {placeholder}; nothing was written.
	ArtifactSlideTextShrunk Code = "artifact.slide_text_shrunk"
	// ArtifactSlideTextOverflow: the slide {slide} puts more in the
	// placeholder {placeholder} than it holds; nothing was written.
	ArtifactSlideTextOverflow Code = "artifact.slide_text_overflow"
	// ArtifactDeckUnreadable: {name} is not a readable presentation;
	// nothing was written.
	ArtifactDeckUnreadable Code = "artifact.deck_unreadable"
	// The answers of a page's brokered request (artifact.fetch), posted to
	// the page, never shown as an error of Kleia.
	//
	// ArtifactFetchRefused: the user has not allowed the host, or refused
	// it; or "don't ask again" asked for a page that may not save a rule
	// (one of any origin but clean).
	ArtifactFetchRefused Code = "artifact.fetch_refused"
	// ArtifactFetchBlocked: the address is on the machine or its local
	// network.
	ArtifactFetchBlocked Code = "artifact.fetch_blocked"
	// ArtifactFetchTooLarge: the response is over 5 MiB.
	ArtifactFetchTooLarge Code = "artifact.fetch_too_large"
	// ArtifactFetchTimeout: the response took over 20 seconds.
	ArtifactFetchTimeout Code = "artifact.fetch_timeout"
	// ArtifactFetchLimit: the page made the requests an opening allows.
	ArtifactFetchLimit Code = "artifact.fetch_limit"
	// ArtifactFetchInvalidURL: the address is not http or https.
	ArtifactFetchInvalidURL Code = "artifact.fetch_invalid_url"
	// ArtifactFetchUnavailable: the site could not be reached.
	ArtifactFetchUnavailable Code = "artifact.fetch_unavailable"
	// ArtifactFetchForbidden: the user's rules forbid artifact.fetch.
	ArtifactFetchForbidden Code = "artifact.fetch_forbidden"
	// ToolFailed: the tool failed while running.
	ToolFailed Code = "tool.failed"
	// ToolTimeout: the tool did not answer in time.
	ToolTimeout Code = "tool.timeout"
	// ToolUnknown: the model asked for a tool that does not exist.
	ToolUnknown Code = "tool.unknown"
	// CostsInvalidMonth: the month {month} is not written YYYY-MM.
	CostsInvalidMonth Code = "costs.invalid_month"
	// KnowledgeEmbedderUnavailable: the embedder cannot answer.
	KnowledgeEmbedderUnavailable Code = "knowledge.embedder_unavailable"
	// KnowledgeEmbedderUnauthorized: the embedding provider refused the key.
	KnowledgeEmbedderUnauthorized Code = "knowledge.embedder_unauthorized"
	// KnowledgeEmbedderRateLimited: the embedding provider's rate limit is
	// reached.
	KnowledgeEmbedderRateLimited Code = "knowledge.embedder_rate_limited"
	// KnowledgeInvalidSource: the source {path} is not an absolute path.
	KnowledgeInvalidSource Code = "knowledge.invalid_source"
	// KnowledgeInvalidScope: a scope's id {id} is empty or used twice.
	KnowledgeInvalidScope Code = "knowledge.invalid_scope"
	// KnowledgeInvalidScopeName: the scope {id} has no name.
	KnowledgeInvalidScopeName Code = "knowledge.invalid_scope_name"
	// KnowledgeDefaultScopeMissing: the default scope {id} is not among the
	// scopes.
	KnowledgeDefaultScopeMissing Code = "knowledge.default_scope_missing"
	// KnowledgeDefaultScopeLocked: the default scope cannot be deleted.
	KnowledgeDefaultScopeLocked Code = "knowledge.default_scope_locked"
	// KnowledgeScopeNotFound: there is no scope {id}.
	KnowledgeScopeNotFound Code = "knowledge.scope_not_found"
	// KnowledgeUnknownKind: a source of the kind {kind}, which ADR 0064
	// does not know.
	KnowledgeUnknownKind Code = "knowledge.unknown_kind"
	// KnowledgeInvalidSourceRef: a source of the kind {kind} with the
	// reference {ref}: missing where the kind needs one, or given where it
	// takes none.
	KnowledgeInvalidSourceRef Code = "knowledge.invalid_source_ref"
	// KnowledgeInvalidRule: a source of the kind {kind} does not accept
	// rules on {dimension} there (include or exclude).
	KnowledgeInvalidRule Code = "knowledge.invalid_rule"
	// KnowledgeInvalidRuleValue: the value {value} of a rule on
	// {dimension} is empty or malformed (a path outside the source, a date
	// that is not YYYY-MM-DD).
	KnowledgeInvalidRuleValue Code = "knowledge.invalid_rule_value"
	// KnowledgeUnknownAccount: an email source names the account
	// {account}, which the settings do not declare (checked when the
	// settings are saved, ADR 0068).
	KnowledgeUnknownAccount Code = "knowledge.unknown_account"
	// KnowledgeContactUnresolved: an email rule on {dimension} names the
	// contact or group {rule}, which no longer resolves (deleted, its
	// account off or unreachable): the rule includes nothing, excludes
	// nothing (ADR 0081).
	KnowledgeContactUnresolved Code = "knowledge.contact_unresolved"
	// KnowledgeSourceNotFound: the scope has no such {kind} source of
	// {ref} to change (it was changed or removed meanwhile).
	KnowledgeSourceNotFound Code = "knowledge.source_not_found"
	// KnowledgeInvalidEmbedder: a provider's embedder needs a model and its
	// dimensions; the errors are per field.
	KnowledgeInvalidEmbedder Code = "knowledge.invalid_embedder"
	// KnowledgeEmbedderDimensionsMismatch: the tested model gives vectors of
	// {actual} values, not the {expected} given.
	KnowledgeEmbedderDimensionsMismatch Code = "knowledge.embedder_dimensions_mismatch"
	// KnowledgeEmbedderNoVector: the tested model answered without a vector:
	// it is not an embedding model.
	KnowledgeEmbedderNoVector Code = "knowledge.embedder_no_vector"
	// KnowledgeEmbedderConsentRequired: the indexed content would leave the
	// computer for the Kleia toolkit {id} with no consent given (a choice
	// written by hand, or a toolkit moved since, E38-21).
	KnowledgeEmbedderConsentRequired Code = "knowledge.embedder_consent_required"
	// KnowledgeStoreUnreachable: the remote knowledge store (Qdrant) does
	// not answer, or answers something unreadable (E38-11).
	KnowledgeStoreUnreachable Code = "knowledge.store_unreachable"
	// KnowledgeStoreUnauthorized: the remote knowledge store refused the key.
	KnowledgeStoreUnauthorized Code = "knowledge.store_unauthorized"
	// KnowledgeStoreRejected: the remote knowledge store refused a request
	// (400), or is older than Qdrant 1.10.
	KnowledgeStoreRejected Code = "knowledge.store_rejected"
	// KnowledgeDocumentTooLarge: a document of an indexed folder, or the
	// text extracted from it, is over the limit of {limit} MiB of the
	// settings; it is not indexed (E25-2, ADR 0066).
	KnowledgeDocumentTooLarge Code = "knowledge.document_too_large"
	// KnowledgeDocumentEncrypted: a document of an indexed folder is
	// protected by a password; it is not indexed.
	KnowledgeDocumentEncrypted Code = "knowledge.document_encrypted"
	// KnowledgeDocumentUnreadable: a document of an indexed folder cannot
	// be read (damaged, or of a format its module does not take).
	KnowledgeDocumentUnreadable Code = "knowledge.document_unreadable"
	// KnowledgeDocumentNoText: no text was found in a document of an
	// indexed folder (a scanned PDF).
	KnowledgeDocumentNoText Code = "knowledge.document_no_text"
	// KnowledgeInvalidAttachmentSize: knowledge.email_attachments.max_mib
	// is not a positive whole number (ADR 0068 § Attachments).
	KnowledgeInvalidAttachmentSize Code = "knowledge.invalid_attachment_size"
	// KnowledgeUnknownAttachmentType: knowledge.email_attachments.types
	// names {type}, a format the index does not read, or names none.
	KnowledgeUnknownAttachmentType Code = "knowledge.unknown_attachment_type"
	// KnowledgeStoreForeignCollection: the collection {collection} exists on
	// the server and is not Kleia's; it is never deleted.
	KnowledgeStoreForeignCollection Code = "knowledge.store_foreign_collection"
	// KnowledgeStoreNotHosted: the Kleia toolkit {id} hosts no semantic
	// index (its gateway has no Qdrant upstream, or predates it, E45-5).
	KnowledgeStoreNotHosted Code = "knowledge.store_not_hosted"
	// KnowledgeStoreConsentRequired: the indexed content would leave the
	// computer for the Kleia toolkit {id} with no consent given (a choice
	// written by hand, or a toolkit moved since, E45-5).
	KnowledgeStoreConsentRequired Code = "knowledge.store_consent_required"
	// MemoryNotFound: the memory {id} does not exist.
	MemoryNotFound Code = "memory.not_found"
	// MemoryIncognito: no memory is saved during an incognito conversation
	// (ADR 0066).
	MemoryIncognito Code = "memory.incognito"
	// FilesNoFolder: no folder is allowed, so no file can be opened.
	FilesNoFolder Code = "files.no_folder"
	// FilesOutsideFolders: the path is outside the allowed folders.
	FilesOutsideFolders Code = "files.outside_folders"
	// FilesProtectedZone: the path is in a protected zone of the application.
	FilesProtectedZone Code = "files.protected_zone"
	// FilesNotFound: the file does not exist (any more).
	FilesNotFound Code = "files.not_found"
	// FilesNotText: the path is not a text file (binary, folder…).
	FilesNotText Code = "files.not_text"
	// FilesNotOpenable: Kleia does not open the file {name} in another
	// application: a file of its kind could run a program.
	FilesNotOpenable Code = "files.not_openable"
	// FilesDocumentTooLarge: files.read refused the document {name}, over
	// the {limit} MiB per file of the attachment limits (E42-46).
	FilesDocumentTooLarge Code = "files.document_too_large"
	// FilesDocumentEncrypted: the document {name} files.read was asked to
	// read is protected by a password.
	FilesDocumentEncrypted Code = "files.document_encrypted"
	// FilesDocumentNoText: no text was found in the document {name} (a
	// photo, a scan the reader could not read).
	FilesDocumentNoText Code = "files.document_no_text"
	// FilesDocumentUnreadable: the reader could not read the document
	// {name} (damaged, or not the format its name suggests).
	FilesDocumentUnreadable Code = "files.document_unreadable"
	// FilesDocumentNoReader: no module of document analysis reads the
	// document {name} of the type {type} (pdf, image, office, other).
	FilesDocumentNoReader Code = "files.document_no_reader"
	// FilesStagedExpired: the file a code run staged under {handle} is no
	// longer kept, dropped past the budget of the staged files (ADR 0087).
	FilesStagedExpired Code = "files.staged_expired"
	// TasksNotFound: no task has the id {id} (any more).
	TasksNotFound Code = "tasks.not_found"
	// TasksInvalid: the task is invalid (empty title, title on several
	// lines, due date not YYYY-MM-DD, unknown priority or status).
	TasksInvalid Code = "tasks.invalid"
	// NotesNotFound: no note has the id {id} (any more).
	NotesNotFound Code = "notes.not_found"
	// NotesInvalid: the note is invalid (empty title, title on several
	// lines, nothing to change, empty search).
	NotesInvalid Code = "notes.invalid"
	// NotesConflict: the note {id} changed since the editor loaded it (an
	// edit of the assistant or by hand); nothing was written.
	NotesConflict Code = "notes.conflict"
	// MCPStartFailed: the MCP server {id} could not be started (program not
	// found, secret missing from the keychain…).
	MCPStartFailed Code = "mcp.start_failed"
	// MCPHandshakeFailed: the MCP server {id} did not answer the MCP
	// handshake or the listing of its tools (address unreachable, not an MCP
	// server…).
	MCPHandshakeFailed Code = "mcp.handshake_failed"
	// MCPCrashed: the MCP server {id} stopped or the connection was lost; it
	// is restarted after a delay.
	MCPCrashed Code = "mcp.crashed"
	// MCPInvalidSchema: the tool {tool} of an MCP server has an input schema
	// the core cannot take (outside the supported subset); it is skipped.
	MCPInvalidSchema Code = "mcp.invalid_schema"
	// MCPNameCollision: the tool {tool} has the same name as another tool
	// once normalised (or the server's id is already the prefix of other
	// tools); it is skipped.
	MCPNameCollision Code = "mcp.name_collision"
	// MCPInvalidToolName: an MCP server offers a tool without a name.
	MCPInvalidToolName Code = "mcp.invalid_tool_name"
	// MCPInvalidServer: the field {field} of the MCP server is invalid.
	MCPInvalidServer Code = "mcp.invalid_server"
	// MCPDuplicateServer: an MCP server already has the id {id}.
	MCPDuplicateServer Code = "mcp.duplicate_server"
	// MCPUnknownServer: no MCP server has the id {id}.
	MCPUnknownServer Code = "mcp.unknown_server"
	// MCPMissingSecret: the secret variable {name} has no value.
	MCPMissingSecret Code = "mcp.missing_secret" //nolint:gosec // G101: an error code, not a credential
	// MCPUnknownPreset: the catalog of MCP servers has no preset {id}.
	MCPUnknownPreset Code = "mcp.unknown_preset"
	// MCPSignInRequired: the server {id} signs in with OAuth and has no
	// valid session; the user signs in from the settings (ADR 0044).
	MCPSignInRequired Code = "mcp.sign_in_required"
	// MCPSignInFailed: the sign-in to the server {id} failed.
	MCPSignInFailed Code = "mcp.sign_in_failed"
	// MCPSignInDenied: the user refused the access to the server {id}.
	MCPSignInDenied Code = "mcp.sign_in_denied"
	// MCPSignInTimeout: the sign-in to the server {id} did not complete in
	// time.
	MCPSignInTimeout Code = "mcp.sign_in_timeout"
	// MCPSignInCancelled: the sign-in to the server {id} was cancelled.
	MCPSignInCancelled Code = "mcp.sign_in_cancelled"
	// MCPOAuthUnsupported: the server {id} does not let Kleia register
	// itself; it needs a client ID of the user's.
	MCPOAuthUnsupported Code = "mcp.oauth_unsupported"
	// MCPReservedID: the id {id} is a built-in module's: its tools would
	// take that module's names (F16-2, ADR 0099).
	MCPReservedID Code = "mcp.reserved_id"
	// AttachmentTooLarge: the file {name} is {size} bytes, over the limit of
	// {limit} bytes per file.
	AttachmentTooLarge Code = "attachment.too_large"
	// AttachmentTooMany: a message has {count} attachments, over the limit
	// of {limit}.
	AttachmentTooMany Code = "attachment.too_many"
	// AttachmentMessageTooLarge: the attachments of a message add up to
	// {size} bytes, over the limit of {limit} bytes per message.
	AttachmentMessageTooLarge Code = "attachment.message_too_large"
	// AttachmentUnsupportedType: the content of the file {name} is not a
	// kind of attachment Kleia takes (detected type {mediaType}).
	AttachmentUnsupportedType Code = "attachment.unsupported_type"
	// AttachmentNotFound: the attachment {id} is no longer stored.
	AttachmentNotFound Code = "attachment.not_found"
	// AttachmentKindNotSupported: Kleia cannot give the model an attachment
	// of kind {kind} yet (the file {name}); nothing was sent.
	AttachmentKindNotSupported Code = "attachment.kind_not_supported"
	// AttachmentIsDirectory: {name} is a folder, not a file.
	AttachmentIsDirectory Code = "attachment.is_directory"
	// AttachmentUnreadable: the file {name} cannot be read.
	AttachmentUnreadable Code = "attachment.unreadable"
	// AttachmentUnsupportedByModel: the model {model} cannot read an
	// attachment of kind {kind} (image…); the message was not sent.
	AttachmentUnsupportedByModel Code = "attachment.unsupported_by_model"
	// AttachmentImagesOmitted is a notice, not a failure: the conversation
	// switched to the model {model}, which cannot read images; the {count}
	// earlier images ({names}, comma-separated file names) reach it as their
	// file name only.
	AttachmentImagesOmitted Code = "attachment.images_omitted"
	// AttachmentMissingOmitted is a notice, not a failure: the bytes of
	// earlier attachments ({names}, comma-separated file names) are no
	// longer stored; the model is told they are no longer available.
	AttachmentMissingOmitted Code = "attachment.missing_omitted"
	// AttachmentOpenFailed: the copy of the attachment {name} could not be
	// written or opened with the system's default application.
	AttachmentOpenFailed Code = "attachment.open_failed"
	// AttachmentSaveFailed: the attachment {name} could not be written where
	// the user chose to save it.
	AttachmentSaveFailed Code = "attachment.save_failed"
	// AttachmentSaveProtected: the user chose to save the attachment {name}
	// in one of Kleia's own folders.
	AttachmentSaveProtected Code = "attachment.save_protected"
	// AttachmentImageTooLarge: the image {name} is {width}×{height} pixels,
	// more than Kleia decodes, or cannot be made small enough for the model.
	AttachmentImageTooLarge Code = "attachment.image_too_large"
	// AttachmentImageUnreadable: the image {name} is corrupt or of a format
	// Kleia cannot decode.
	AttachmentImageUnreadable Code = "attachment.image_unreadable"
	// AttachmentTooManyImages: the message holds {count} images, over the
	// limit of {limit} per request of the model {model}; nothing was sent.
	AttachmentTooManyImages Code = "attachment.too_many_images"
	// AttachmentImagesTooLarge: the images of the message add up to {size}
	// bytes once prepared, over the {limit} bytes per request of the model
	// {model}; nothing was sent.
	AttachmentImagesTooLarge Code = "attachment.images_too_large"
	// AttachmentImagesTrimmed is a notice, not a failure: the {count}
	// earlier images ({names}, comma-separated file names) are over the
	// image limits of the model {model}; it gets their file name only.
	AttachmentImagesTrimmed Code = "attachment.images_trimmed"
	// AttachmentConversionFailed: the photo {name} could not be converted to
	// JPEG.
	AttachmentConversionFailed Code = "attachment.conversion_failed"
	// AttachmentBinary: the file {name} holds binary content, not text of a
	// charset Kleia decodes, nor a format it takes.
	AttachmentBinary Code = "attachment.binary"
	// AttachmentOverBudget: the text of {name} is {size} bytes, over the
	// text budget of {limit} bytes ({lines} lines, {keptLines} fit): the
	// user chooses to send it truncated or summarized, or removes it.
	AttachmentOverBudget Code = "attachment.over_budget"
	// AttachmentSummaryMissing: {name} was sent as its summary, but no
	// summary of it is ready.
	AttachmentSummaryMissing Code = "attachment.summary_missing"
	// AttachmentSummaryFailed: the summary of {name} could not be made (the
	// model failed or answered nothing).
	AttachmentSummaryFailed Code = "attachment.summary_failed"
	// AttachmentEncrypted: the document {name} (a PDF, an Office document)
	// is protected by a password; Kleia does not open it.
	AttachmentEncrypted Code = "attachment.encrypted"
	// AttachmentNoTextLayer: the PDF {name} holds no selectable text (a
	// scan), and the model does not read PDFs natively; OCR is E13-5.
	AttachmentNoTextLayer Code = "attachment.no_text_layer"
	// AttachmentDocumentUnreadable: Kleia could not extract the text of
	// {name} (a damaged file, or one too complex), for a model that does
	// not read it natively.
	AttachmentDocumentUnreadable Code = "attachment.document_unreadable"
	// AttachmentTooManyPages: the PDF {name} has {pages} pages, over the
	// limit of {limit} pages of the settings.
	AttachmentTooManyPages Code = "attachment.too_many_pages"
	// AttachmentPDFAsText is a notice, not a failure: the PDFs {names}
	// (comma-separated file names) are over what the model {model} reads
	// natively in one request (pages or size): it reads their extracted
	// text instead.
	AttachmentPDFAsText Code = "attachment.pdf_as_text"
	// AttachmentDocumentsOmitted is a notice, not a failure: the model
	// {model} does not read PDFs natively and no text could be extracted
	// from the earlier documents {names} (comma-separated file names); it
	// gets their file name only.
	AttachmentDocumentsOmitted Code = "attachment.documents_omitted"
	// AttachmentLegacyOffice: {name} is a legacy Office document of the
	// {format} format (doc, xls, ppt): Kleia reads the newer format only,
	// the user saves it again as docx, xlsx or pptx (E17-11).
	AttachmentLegacyOffice Code = "attachment.legacy_office"
	// AttachmentOfficeUnreadable: Kleia could not extract the text of the
	// Office document {name} (damaged, too large once uncompressed, too
	// complex).
	AttachmentOfficeUnreadable Code = "attachment.office_unreadable"
	// AttachmentOfficeOmitted is a notice, not a failure: no text could be
	// extracted any more from the earlier office documents {names}
	// (comma-separated file names); the model gets their file name only.
	AttachmentOfficeOmitted Code = "attachment.office_omitted"
	// AttachmentTranscriptMissing: the audio or video {name} is not
	// transcribed yet: the message waits for its transcript (E17-13).
	AttachmentTranscriptMissing Code = "attachment.transcript_missing"
	// AttachmentAudioUnreadable: the sound of {name} cannot be decoded (not
	// audio, damaged, a video without a sound track).
	AttachmentAudioUnreadable Code = "attachment.audio_unreadable"
	// AttachmentTooLong: {name} lasts longer than the limit of {limit}
	// minutes of the settings (attachments.max_audio_minutes).
	AttachmentTooLong Code = "attachment.too_long"
	// TranscriptionUnavailable: the chosen transcriber cannot run (no
	// choice applied yet, a provider that fails with no code of its own).
	TranscriptionUnavailable Code = "transcription.unavailable"
	// TranscriptionNotConfigured: no provider is chosen for transcription
	// (ADR 0057): the attachments and the dictation point to Settings ›
	// Transcription (E38-16).
	TranscriptionNotConfigured Code = "transcription.not_configured"
	// TranscriptionLanguageUnsupported: the provider does not know the
	// language {language} of the settings; without {language}, the one it
	// detected.
	TranscriptionLanguageUnsupported Code = "transcription.language_unsupported"
	// TranscriptionFileTooLarge: the recording is larger than the upload
	// limit of {limit} MiB of the transcription provider, and no system
	// ffmpeg can cut it; with {source} "provider", the provider refused a
	// part of {limit} MiB as too large (its own limit is lower).
	TranscriptionFileTooLarge Code = "transcription.file_too_large"
	// TranscriptionFormatUnsupported: the transcription provider does not
	// take recordings of the format {format}, and no system ffmpeg can
	// convert it.
	TranscriptionFormatUnsupported Code = "transcription.format_unsupported"
	// DictationUnreadable: the recording of a dictation is empty or its
	// sound cannot be decoded (E17-14).
	DictationUnreadable Code = "dictation.unreadable"
	// DictationTooLong: the recording of a dictation lasts longer than the
	// limit of {limit} minutes of the settings (attachments.max_audio_minutes),
	// or is larger than the per-file size limit.
	DictationTooLong Code = "dictation.too_long"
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
	// grant the reading of the mail (ADR 0027).
	EmailSignInDenied Code = "email.sign_in_denied"
	// EmailSignInTimeout: the sign-in of {account} did not complete in time.
	EmailSignInTimeout Code = "email.sign_in_timeout"
	// EmailSendNotGranted: {account} was not granted sending.
	EmailSendNotGranted Code = "email.send_not_granted"
	// EmailAutomationDenied: the system does not allow Kleia to control the
	// mail app of {account} (ADR 0029).
	EmailAutomationDenied Code = "email.automation_denied"
	// EmailAppUnavailable: the mail app of {account} is not available on
	// this computer.
	EmailAppUnavailable Code = "email.app_unavailable"
	// EmailAppAccountMissing: the mail app no longer holds the account
	// behind {account}.
	EmailAppAccountMissing Code = "email.app_account_missing"
	// EmailIndexingUnsupported: the mail of {account} cannot be indexed
	// for the semantic search yet (ADR 0068): a mail-app account (Apple
	// Mail, classic Outlook), or a mailbox that lists no ids or folders.
	EmailIndexingUnsupported Code = "email.indexing_unsupported"
	// EmailAttachmentTooLarge: the attachment {name}, once encoded in
	// base64, weighs {size} bytes, over the limit of {limit} bytes of an
	// email's attachments (ADR 0085).
	EmailAttachmentTooLarge Code = "email.attachment_too_large"
	// EmailAttachmentsTooLarge: the attachments of an email, once encoded in
	// base64, weigh {size} bytes together, over the limit of {limit} bytes
	// (ADR 0085).
	EmailAttachmentsTooLarge Code = "email.attachments_too_large"
	// EmailAttachmentChanged: the attachment {name} was changed or deleted
	// since the user approved the email; nothing was sent (ADR 0085).
	EmailAttachmentChanged Code = "email.attachment_changed"
	// EmailAttachmentNameTaken: two attachments are named {name} (without
	// case) and the account's mail app attaches each under its own name
	// (ADR 0085).
	EmailAttachmentNameTaken Code = "email.attachment_name_taken"
	// EmailAttachmentsTooLargeForAccount: the email with its attachments
	// would weigh {size} bytes once sent from {account}, over the limit of
	// {limit} bytes of the account's server (Outlook's direct send, ADR
	// 0085).
	EmailAttachmentsTooLargeForAccount Code = "email.attachments_too_large_for_account"
	// CalendarUnknownAccount: {account} is not a calendar account, nor a
	// connected email account whose calendar can be turned on, or its
	// stamp no longer matches (ADR 0080).
	CalendarUnknownAccount Code = "calendar.unknown_account"
	// CalendarInvalidAccount: the configuration of the calendar account
	// {account} cannot be used.
	CalendarInvalidAccount Code = "calendar.invalid_account"
	// CalendarNoClient: this build of Kleia carries no OAuth client of its
	// own for the provider of the calendar of {account} (ADR 0042).
	CalendarNoClient Code = "calendar.no_client"
	// CalendarAccountMismatch: the sign-in of the calendar of {account}
	// came back with another address than the email account's.
	CalendarAccountMismatch Code = "calendar.account_mismatch"
	// CalendarScopeMissing: the sign-in of the calendar of {account} did
	// not grant the calendar; the mail keeps working.
	CalendarScopeMissing Code = "calendar.scope_missing"
	// CalendarAccountIDTaken: another calendar account already holds the
	// id {account}.
	CalendarAccountIDTaken Code = "calendar.account_id_taken"
	// CalendarSignInDenied: the user refused the sign-in of the calendar of
	// {account}.
	CalendarSignInDenied Code = "calendar.sign_in_denied"
	// CalendarSignInTimeout: the sign-in of the calendar of {account} did
	// not complete in time.
	CalendarSignInTimeout Code = "calendar.sign_in_timeout"
	// CalendarAuthFailed: the provider refused the credentials of the
	// calendar of {account}.
	CalendarAuthFailed Code = "calendar.auth_failed"
	// CalendarUnreachable: the calendar of {account} does not answer.
	CalendarUnreachable Code = "calendar.unreachable"
	// CalendarTLS: the secure connection to the calendar of {account}
	// failed.
	CalendarTLS Code = "calendar.tls"
	// CalendarEventNotFound: the event no longer exists, or its reference
	// is unknown.
	CalendarEventNotFound Code = "calendar.event_not_found"
	// CalendarEventChanged: the event changed since it was read; it was not
	// overwritten.
	CalendarEventChanged Code = "calendar.event_changed"
	// CalendarReadOnly: the calendar of {account} cannot be written.
	CalendarReadOnly Code = "calendar.read_only"
	// CalendarNoAccount: no calendar account is turned on (E29-5).
	CalendarNoAccount Code = "calendar.no_account"
	// CalendarAutomationDenied: the system, or classic Outlook, does not
	// allow Kleia to control the calendar app of {account} (ADR 0080).
	CalendarAutomationDenied Code = "calendar.automation_denied"
	// CalendarAppUnavailable: the calendar app of {account} is not
	// available on this computer.
	CalendarAppUnavailable Code = "calendar.app_unavailable"
	// CalendarAppAccountMissing: the calendar app no longer holds the
	// account behind {account}.
	CalendarAppAccountMissing Code = "calendar.app_account_missing"
	// CalendarTLSRequired: the CalDAV server of {account} is not reached
	// over HTTPS (ADR 0080).
	CalendarTLSRequired Code = "calendar.tls_required"
	// CalendarPathNotAllowed: the .ics file or folder of {account} is
	// outside the allowed folders, or in a protected zone.
	CalendarPathNotAllowed Code = "calendar.path_not_allowed"
	// CalendarDiscoveryFailed: no CalDAV calendar was found at the address
	// of {account}, or only on another host than the one typed: the full
	// URL of the calendars must be given.
	CalendarDiscoveryFailed Code = "calendar.discovery_failed"
	// ContactsUnknownAccount: {account} is not a contacts account, nor a
	// connected email account whose contacts can be turned on, or its
	// stamp no longer matches (ADR 0081).
	ContactsUnknownAccount Code = "contacts.unknown_account"
	// ContactsInvalidAccount: the configuration of the contacts account
	// {account} cannot be used.
	ContactsInvalidAccount Code = "contacts.invalid_account"
	// ContactsNoClient: this build of Kleia carries no OAuth client of its
	// own for the provider of the contacts of {account} (ADR 0042).
	ContactsNoClient Code = "contacts.no_client"
	// ContactsAccountMismatch: the sign-in of the contacts of {account}
	// came back with another address than the email account's.
	ContactsAccountMismatch Code = "contacts.account_mismatch"
	// ContactsScopeMissing: the sign-in of the contacts of {account} did
	// not grant the contacts; the mail and the calendar keep working.
	ContactsScopeMissing Code = "contacts.scope_missing"
	// ContactsAccountIDTaken: another contacts account already holds the
	// id {account}.
	ContactsAccountIDTaken Code = "contacts.account_id_taken"
	// ContactsSignInDenied: the user refused the sign-in of the contacts of
	// {account}.
	ContactsSignInDenied Code = "contacts.sign_in_denied"
	// ContactsSignInTimeout: the sign-in of the contacts of {account} did
	// not complete in time.
	ContactsSignInTimeout Code = "contacts.sign_in_timeout"
	// ContactsAuthFailed: the provider refused the credentials of the
	// contacts of {account}.
	ContactsAuthFailed Code = "contacts.auth_failed"
	// ContactsUnreachable: the contacts of {account} do not answer.
	ContactsUnreachable Code = "contacts.unreachable"
	// ContactsTLS: the secure connection to the contacts of {account}
	// failed.
	ContactsTLS Code = "contacts.tls"
	// ContactsContactNotFound: the contact no longer exists, or its
	// reference is unknown.
	ContactsContactNotFound Code = "contacts.contact_not_found"
	// ContactsContactChanged: the contact changed since it was read; it was
	// not overwritten.
	ContactsContactChanged Code = "contacts.contact_changed"
	// ContactsReadOnly: the contacts of {account} cannot be written.
	ContactsReadOnly Code = "contacts.read_only"
	// ContactsAutomationDenied: the system, or classic Outlook, does not
	// allow Kleia to control the contacts app of {account} (ADR 0081).
	ContactsAutomationDenied Code = "contacts.automation_denied"
	// ContactsAppUnavailable: the contacts app of {account} is not
	// available on this computer.
	ContactsAppUnavailable Code = "contacts.app_unavailable"
	// ContactsAppAccountMissing: the contacts app no longer holds the
	// account behind {account}.
	ContactsAppAccountMissing Code = "contacts.app_account_missing"
	// ContactsTLSRequired: the CardDAV server of {account} is not reached
	// over HTTPS (ADR 0081).
	ContactsTLSRequired Code = "contacts.tls_required"
	// ContactsPathNotAllowed: the .vcf file or folder of {account} is
	// outside the allowed folders, or in a protected zone.
	ContactsPathNotAllowed Code = "contacts.path_not_allowed"
	// ContactsNoAccount: no contacts account is turned on (E28-5).
	ContactsNoAccount Code = "contacts.no_account"
	// ContactsAccountRequired: several writable contacts accounts are
	// turned on and the creation names none (E28-5).
	ContactsAccountRequired Code = "contacts.account_required"
	// ContactsTruncated: {account} holds more than {max} contacts; the
	// search indexes the first {max} it reads (ADR 0081, § Limits).
	ContactsTruncated Code = "contacts.truncated"
	// SettingsSignInRequired: the account {id} must be signed in from its
	// form before it is saved (ADR 0028).
	SettingsSignInRequired Code = "settings.sign_in_required"
	// SkillsNotFound: no skill is named {name} (any more).
	SkillsNotFound Code = "skills.not_found"
	// SkillsDuplicate: a skill is already named {name}.
	SkillsDuplicate Code = "skills.duplicate"
	// SkillsInvalidName: the name {name} is not 1 to 64 lowercase letters,
	// digits and single hyphens, or is not the name of its folder.
	SkillsInvalidName Code = "skills.invalid_name"
	// SkillsMissingManifest: the skill has no SKILL.md at its root.
	SkillsMissingManifest Code = "skills.missing_manifest"
	// SkillsInvalidManifest: the field {field} of SKILL.md is missing or
	// invalid (front_matter, name, description, version, allowed-tools,
	// instructions).
	SkillsInvalidManifest Code = "skills.invalid_manifest"
	// SkillsInvalidFile: the file {path} is not allowed in a skill (not a
	// text file of an allowed type, a link, a path outside the skill).
	SkillsInvalidFile Code = "skills.invalid_file"
	// SkillsTooLarge: the skill exceeds the limit {limit} (instructions,
	// file, files, total, depth); {path} names the file when one is at fault.
	SkillsTooLarge Code = "skills.too_large"
	// SkillsDisabled: the skill {name} is disabled; the assistant cannot
	// load it.
	SkillsDisabled Code = "skills.disabled"
	// SkillsUnknownResource: the skill {name} has no resource {path}.
	SkillsUnknownResource Code = "skills.unknown_resource"
	// SkillsContextExceeded: the skill {name} needs about {tokens} tokens,
	// more than the {remaining} left in the model's context window; it is
	// not loaded rather than truncated.
	SkillsContextExceeded Code = "skills.context_exceeded"

	// CLIBinaryMissing: the program {binary} is not installed (F16-2,
	// ADR 0099 restating ADR 0053).
	CLIBinaryMissing Code = "cli.binary_missing"
	// CLIProcessFailed: the program {binary} is installed but could not
	// start.
	CLIProcessFailed Code = "cli.process_failed"
	// CLIUnknownCommand: {command} is not a subcommand of the program's
	// profile.
	CLIUnknownCommand Code = "cli.unknown_command"
	// CLIForbiddenCommand: {command} is a subcommand Kleia never runs.
	CLIForbiddenCommand Code = "cli.forbidden_command"
	// CLIFlagNotAllowed: the flag {flag} is not allowed for the subcommand.
	CLIFlagNotAllowed Code = "cli.flag_not_allowed"
	// CLIFlagValue: the value of the flag {flag} is missing, unexpected or
	// not allowed.
	CLIFlagValue Code = "cli.flag_value"
	// CLITooManyArguments: the subcommand takes at most {max} arguments.
	CLITooManyArguments Code = "cli.too_many_arguments"
	// CLIWrongEffect: {command} belongs to another effect class: the call
	// goes to the tool {tool}.
	CLIWrongEffect Code = "cli.wrong_effect"
	// PandocPDFFromTeX: a PDF is never made from the {reader} input (LaTeX
	// or reStructuredText): TeX would read the files it names (F16-4,
	// ADR 0099, audit K-9).
	PandocPDFFromTeX Code = "pandoc.pdf_from_tex"

	// GHNotAuthenticated: gh is not signed in to GitHub (E13-2, F16-3).
	GHNotAuthenticated Code = "gh.not_authenticated"
	// GHRepoNotAllowed: the repository {repo} is outside the allowlist of
	// the settings.
	GHRepoNotAllowed Code = "gh.repo_not_allowed"
	// GHRepoRequired: the settings restrict the repositories, and the call
	// names none.
	GHRepoRequired Code = "gh.repo_required"
	// GHEndpointRefused: the settings restrict the repositories, and the gh
	// api endpoint {endpoint} cannot be tied to one.
	GHEndpointRefused Code = "gh.endpoint_refused"
	// GHHostRefused: {value} is not on the GitHub host {host} of the
	// settings: a HOST/ prefix, or an address on another host (audit K-2).
	GHHostRefused Code = "gh.host_refused"

	// BashSandboxUnavailable: the computer has no sandbox for scripts, and
	// the settings do not allow them without one (F16-6, ADR 0099
	// restating ADR 0054).
	BashSandboxUnavailable Code = "bash.sandbox_unavailable"
	// BashNetworkUnavailable: the script asks for the network, and the
	// sandbox cannot give it: on Linux neither pasta nor slirp4netns is
	// installed (ADR 0099).
	BashNetworkUnavailable Code = "bash.network_unavailable"

	// DocumentAnalysisNotConfigured: nothing reads documents of the type
	// {type} (pdf, image, office, ebook, other): the Kleia toolkit is not
	// chosen, not consented to, or does not read the type (E38-4).
	DocumentAnalysisNotConfigured Code = "document_analysis.not_configured"
	// EmbeddingNotConfigured: no embedder is chosen for the semantic search
	// (E38-17, ADR 0057); the user chooses one in Settings › Semantic search.
	EmbeddingNotConfigured Code = "embedding.not_configured"
	// DocumentAnalysisTooLarge: the document is over the {limit} {unit}
	// (mib) the Kleia toolkit takes.
	DocumentAnalysisTooLarge Code = "document_analysis.too_large"

	// Jobs of the toolkit gateway (E45-3, ADR 0084).

	// SettingsProviderBusy: the toolkit {id} is busy (its queue is full or
	// its disk budget spent): try again later.
	SettingsProviderBusy Code = "settings.provider_busy"
	// SettingsProviderTimeout: the toolkit {id} did not finish the work of
	// {capability} (document_analysis, transcription) within the cap; the
	// interface words a recording's own way (E45-4).
	SettingsProviderTimeout Code = "settings.provider_timeout"

	// The light model on the toolkit gateway (F15-3, ADR 0098).

	// LightModelInputTooLong: the input sent to the toolkit's light model
	// is over its {limit} tokens.
	LightModelInputTooLong Code = "light_model.input_too_long"
	// LightModelRateLimited: the toolkit's light model takes no more calls
	// for now; it asked to wait {retry_after} seconds.
	LightModelRateLimited Code = "light_model.rate_limited"
)

// Catalogue returns every code, sorted.
func Catalogue() []Code {
	codes := []Code{
		Internal, Cancelled, AgentTurnLimit, AgentBusy, AgentNotResumable, AgentToolsUnavailable, ModelFailed, ModelNotConfigured,
		ModelUnauthorized, ModelUnreachable, ModelRateLimited, ModelContextTooLong, ModelNotFound,
		SubagentLimitReached, SubagentStopped, SubagentStoppedAnswerEnded, SubagentCancelledByUser, SettingsInvalidSubAgents,
		SubagentUnknownAgent, SubagentAgentUnavailable, SubagentAgentDisabled, SubagentDraftFailed,
		AgentProfileInvalidFormat, AgentProfileInvalidName, AgentProfileMissingDescription, AgentProfileMissingPrompt,
		AgentProfileNoTools, AgentProfileUnknownTool, AgentProfileForbiddenTool, AgentProfileInvalidModel,
		AgentProfileTooLong, AgentProfileDuplicateName, AgentProfileNotFound,
		ConversationNotFound, ConversationExportRefused, ConversationExportFailed, SettingsInvalid, SettingsUnsupportedLanguage,
		CommandInvalidArguments, CommandConversationSettingsUnavailable, CommandGrantUnsaved, CommandChangedWhileWaiting, SettingsAboveCeiling, ApprovalNotFound, ToolFailed, ToolTimeout, ToolUnknown,
		SettingsInvalidPattern, SettingsInvalidConstraint, PermissionsDomainPublicSuffix, SettingsInvalidGrant, SettingsChangePending, SettingsInvalidBudget, SettingsInvalidFolder, SettingsInvalidURL, SettingsUnknownProvider,
		SettingsTemplateOutsideFolders, SettingsTemplateNotPresentation,
		SettingsProviderUnreachable, SettingsProviderUnauthorized, SettingsProviderKeyMissing, SettingsProviderUnsupported,
		SettingsConsentRequired, SettingsInsecureTransport, SettingsToolkitOutdated,
		SettingsKeychainUnavailable, SettingsUnknownModule, SettingsInvalidConfig, FormUnsupportedSchema,
		SettingsAccountIDInvalid, SettingsAccountIDTooLong, SettingsAccountExists, SettingsUnknownAccount,
		SettingsUnknownAccountKind, SettingsAccountTestUnsupported, SettingsSignInRequired,
		QuestionNotFound, QuestionInvalidAnswer,
		CodeTimeout, CodeMemory, CodeOutputLimit, CodeRunsExhausted, CodeEngineUnavailable, CodeRunNotFound,
		CodeInputTooLarge, CodeOutputTooLarge, CodeStagedNotFound,
		ArtifactExternalReference, ArtifactUnsupportedKind, ArtifactPassageNotFound, ArtifactPassageAmbiguous,
		ArtifactFileMissing, ArtifactNotFound,
		ArtifactSlideFreeShape, ArtifactSlideMovedPlaceholder, ArtifactSlideTextShrunk, ArtifactSlideTextOverflow,
		ArtifactDeckUnreadable,
		ArtifactFetchRefused, ArtifactFetchBlocked, ArtifactFetchTooLarge, ArtifactFetchTimeout, ArtifactFetchLimit,
		ArtifactFetchInvalidURL, ArtifactFetchUnavailable, ArtifactFetchForbidden,
		CostsInvalidMonth, MemoryNotFound, MemoryIncognito,
		FilesNoFolder, FilesOutsideFolders, FilesProtectedZone, FilesNotFound, FilesNotText, FilesNotOpenable,
		FilesDocumentTooLarge, FilesDocumentEncrypted, FilesDocumentNoText, FilesDocumentUnreadable,
		FilesDocumentNoReader, FilesStagedExpired,
		TasksNotFound, TasksInvalid, NotesNotFound, NotesInvalid, NotesConflict,
		MCPStartFailed, MCPHandshakeFailed, MCPCrashed, MCPInvalidSchema, MCPNameCollision, MCPInvalidToolName,
		MCPInvalidServer, MCPDuplicateServer, MCPUnknownServer, MCPMissingSecret, MCPUnknownPreset,
		MCPSignInRequired, MCPSignInFailed, MCPSignInDenied, MCPSignInTimeout, MCPSignInCancelled, MCPOAuthUnsupported,
		AttachmentTooLarge, AttachmentTooMany, AttachmentMessageTooLarge, AttachmentUnsupportedType,
		AttachmentNotFound, AttachmentKindNotSupported, AttachmentIsDirectory, AttachmentUnreadable,
		AttachmentUnsupportedByModel, AttachmentImagesOmitted, AttachmentMissingOmitted,
		AttachmentOpenFailed, AttachmentSaveFailed, AttachmentSaveProtected,
		AttachmentImageTooLarge, AttachmentImageUnreadable, AttachmentTooManyImages,
		AttachmentImagesTooLarge, AttachmentImagesTrimmed, AttachmentConversionFailed,
		AttachmentBinary, AttachmentOverBudget, AttachmentSummaryMissing, AttachmentSummaryFailed,
		AttachmentEncrypted, AttachmentNoTextLayer, AttachmentDocumentUnreadable, AttachmentTooManyPages,
		AttachmentPDFAsText, AttachmentDocumentsOmitted, AttachmentLegacyOffice, AttachmentOfficeUnreadable,
		AttachmentOfficeOmitted, AttachmentTranscriptMissing, AttachmentAudioUnreadable, AttachmentTooLong,
		TranscriptionUnavailable, TranscriptionNotConfigured, TranscriptionLanguageUnsupported,
		TranscriptionFileTooLarge, TranscriptionFormatUnsupported,
		DictationUnreadable, DictationTooLong,
		EmailNoAccount, EmailUnknownAccount, EmailUnreachable, EmailAuthFailed, EmailTLS,
		EmailMessageNotFound, EmailInvalidMessageID, EmailSignInDenied, EmailSignInTimeout, EmailSendNotGranted,
		EmailAutomationDenied, EmailAppUnavailable, EmailAppAccountMissing, EmailIndexingUnsupported,
		EmailAttachmentTooLarge, EmailAttachmentsTooLarge, EmailAttachmentChanged, EmailAttachmentsTooLargeForAccount, EmailAttachmentNameTaken,
		CalendarUnknownAccount, CalendarInvalidAccount, CalendarNoClient,
		CalendarAccountMismatch, CalendarScopeMissing, CalendarAccountIDTaken,
		CalendarSignInDenied, CalendarSignInTimeout, CalendarAuthFailed, CalendarUnreachable, CalendarTLS,
		CalendarEventNotFound, CalendarEventChanged, CalendarReadOnly,
		CalendarNoAccount,
		CalendarAutomationDenied, CalendarAppUnavailable, CalendarAppAccountMissing,
		CalendarTLSRequired, CalendarPathNotAllowed, CalendarDiscoveryFailed,
		ContactsUnknownAccount, ContactsInvalidAccount, ContactsNoClient,
		ContactsAccountMismatch, ContactsScopeMissing, ContactsAccountIDTaken,
		ContactsSignInDenied, ContactsSignInTimeout, ContactsAuthFailed, ContactsUnreachable, ContactsTLS,
		ContactsContactNotFound, ContactsContactChanged, ContactsReadOnly,
		ContactsAutomationDenied, ContactsAppUnavailable, ContactsAppAccountMissing,
		ContactsTLSRequired, ContactsPathNotAllowed,
		ContactsNoAccount, ContactsAccountRequired, ContactsTruncated,
		KnowledgeEmbedderUnavailable,
		KnowledgeEmbedderUnauthorized, KnowledgeEmbedderRateLimited, KnowledgeInvalidSource, KnowledgeInvalidEmbedder,
		KnowledgeInvalidScope, KnowledgeInvalidScopeName, KnowledgeDefaultScopeMissing, KnowledgeDefaultScopeLocked,
		KnowledgeScopeNotFound, KnowledgeUnknownKind, KnowledgeInvalidSourceRef, KnowledgeInvalidRule,
		KnowledgeInvalidRuleValue, KnowledgeUnknownAccount, KnowledgeSourceNotFound, KnowledgeContactUnresolved,
		KnowledgeEmbedderDimensionsMismatch, KnowledgeEmbedderNoVector, KnowledgeEmbedderConsentRequired,
		KnowledgeStoreUnreachable, KnowledgeStoreUnauthorized, KnowledgeStoreRejected, KnowledgeStoreForeignCollection,
		KnowledgeDocumentTooLarge, KnowledgeDocumentEncrypted, KnowledgeDocumentUnreadable, KnowledgeDocumentNoText,
		KnowledgeInvalidAttachmentSize, KnowledgeUnknownAttachmentType,
		// E45-5
		KnowledgeStoreNotHosted, KnowledgeStoreConsentRequired,
		SkillsNotFound, SkillsDuplicate, SkillsInvalidName, SkillsMissingManifest, SkillsInvalidManifest,
		SkillsInvalidFile, SkillsTooLarge, SkillsDisabled, SkillsUnknownResource,
		SkillsContextExceeded,
		// F16-2
		CLIBinaryMissing, CLIProcessFailed, CLIUnknownCommand, CLIForbiddenCommand,
		CLIFlagNotAllowed, CLIFlagValue, CLITooManyArguments, CLIWrongEffect,
		// F16-3
		GHNotAuthenticated, GHRepoNotAllowed, GHRepoRequired, GHEndpointRefused, GHHostRefused,
		MCPReservedID,
		// F16-4
		PandocPDFFromTeX,
		// F16-6
		BashSandboxUnavailable,
		BashNetworkUnavailable,
		DocumentAnalysisNotConfigured, DocumentAnalysisTooLarge, EmbeddingNotConfigured,
		// E45-3
		SettingsProviderBusy, SettingsProviderTimeout,
		// F15-3
		LightModelInputTooLong, LightModelRateLimited,
	}
	sort.Slice(codes, func(i, j int) bool { return codes[i] < codes[j] })
	return codes
}

// PassesThroughTranscription tells a code a remote transcriber gives its
// failures that the callers of ports.Transcriber keep as it is: a settings
// code of its provider, no provider chosen, or the limit or format the
// provider refused.
func PassesThroughTranscription(code Code) bool {
	return strings.HasPrefix(string(code), "settings.") || code == TranscriptionNotConfigured ||
		code == TranscriptionFileTooLarge || code == TranscriptionFormatUnsupported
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
