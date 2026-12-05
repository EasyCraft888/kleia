# Architecture decisions (ADRs)

One record per decision: context, decision, consequences. An accepted
decision is not rewritten: it is replaced by a new record that declares it
"superseded".

| No. | Decision | Status |
| --- | --- | --- |
| [0001](0001-hexagonal-architecture.md) | Hexagonal architecture | Accepted |
| [0002](0002-wails-v3.md) | Wails v3 for the desktop application | Accepted |
| [0003](0003-wasm-plugins.md) | WebAssembly as the default plugin format | Superseded by 0086 |
| [0004](0004-mcp-rather-than-grpc.md) | MCP rather than gRPC for the plugin protocol | Accepted (superseded in part by 0086) |
| [0005](0005-command-model.md) | Command model for tool execution | Accepted (amended by 0021, 0025, 0060, 0069) |
| [0006](0006-embedded-user-documentation.md) | Embedded user documentation and Markdown rendering | Accepted (amended in part by 0040 and 0046) |
| [0007](0007-test-strategy.md) | Test strategy and Gherkin scenarios | Accepted (language superseded by 0008) |
| [0008](0008-english-repository-language.md) | English as the repository language | Accepted |
| [0009](0009-generated-forms-json-schema.md) | Generated forms from JSON Schema | Accepted (amended in part by 0050, 0051) |
| [0010](0010-i18n-library.md) | i18next for the interface translations | Accepted |
| [0011](0011-structured-tool-results.md) | Structured tool results for views | Accepted |
| [0012](0012-handler-raises-untrusted-mark.md) | A handler can raise the untrusted mark, never lower it | Accepted (supplements 0005) |
| [0013](0013-mcp-client.md) | MCP client: the official Go SDK, and MCP tools are never trusted | Accepted (supplements 0004) |
| [0014](0014-local-semantic-search.md) | Local semantic search: sqlite-vec, an Embedder port and an embedded llama-server | Accepted (superseded in part by 0057; amended in part by 0058, 0064; superseded in part by 0086) |
| [0017](0017-skills.md) | Skills: Agent Skills folders, instructions only | Accepted |
| [0018](0018-imap-library.md) | go-imap v2 for the IMAP adapter | Accepted (amended by 0024) |
| [0019](0019-module-accounts.md) | Module accounts | Accepted |
| [0020](0020-smtp-library.md) | go-smtp for the SMTP adapter | Accepted (amended by 0024) |
| [0021](0021-tool-preparation.md) | Tool preparation before approval | Accepted (amended by 0026; amended in part by 0085) |
| [0022](0022-untrusted-email-html.md) | Rendering untrusted email HTML | Accepted |
| [0023](0023-edited-arguments-reported-to-the-model.md) | Edited arguments are reported to the model | Accepted (amended by 0026) |
| [0024](0024-sent-copy.md) | Copy of sent mail to the Sent folder | Accepted |
| [0025](0025-tool-warnings-in-the-journal.md) | Tool warnings in the journal | Accepted (amended in part by 0054; superseded in part by 0086) |
| [0026](0026-reply-threading.md) | Replies: one bounded read before approval | Accepted |
| [0027](0027-oauth-sign-in-for-mail-providers.md) | OAuth 2.0 sign-in for mail providers | Accepted (amended in part by 0041) |
| [0028](0028-account-connection-in-settings.md) | Connecting an account in the settings | Accepted |
| [0029](0029-mail-app-automation.md) | Installed mail apps through their automation interface | Accepted (amended in part by 0085) |
| [0030](0030-attachments.md) | Attachments: a content-addressed copy, with the user's provenance | Accepted (embedded reader superseded by 0057) |
| [0031](0031-wasm-plugin-crash.md) | Wasm plugin crash | Superseded by 0086 |
| [0032](0032-plugin-acceptance-marker.md) | Plugin acceptance marker | Superseded by 0086 |
| [0033](0033-plugin-archive.md) | Plugin archive format | Superseded by 0086 |
| [0034](0034-wasm-host-abi.md) | Wasm host ABI | Superseded by 0086 |
| [0035](0035-plugin-signature-envelope.md) | Plugin signature envelope | Superseded by 0086 |
| [0036](0036-incognito-mode.md) | Incognito mode: suspending the recording, never the checks | Accepted (amends 0005 in part; superseded in part by 0066) |
| [0037](0037-local-transcription.md) | Local transcription: whisper.cpp and an LGPL ffmpeg, fetched at first use | Proposed (superseded in part by 0057) |
| [0038](0038-audio-video-transcripts.md) | Audio and video attachments: the model reads a stored transcript | Proposed |
| [0039](0039-dictation.md) | Dictation: captured by the webview, transcribed locally, nothing kept | Proposed (superseded in part by 0057) |
| [0040](0040-user-guide-language-and-layout.md) | User guide: English source, French translation | Accepted (amends 0006 in part) |
| [0041](0041-kleia-google-client.md) | Kleia's own Google OAuth client, linked in at build time | Accepted (amends 0027 in part; amended in part by 0042) |
| [0042](0042-gmail-kleia-client-only.md) | Gmail signs in with Kleia's client only | Accepted (amends 0041 in part) |
| [0043](0043-mcp-catalog.md) | A catalog of well-known MCP servers | Accepted (amended in part by 0044) |
| [0044](0044-mcp-oauth-sign-in.md) | OAuth sign-in for remote MCP servers | Accepted (amends 0043 in part; amended in part by 0049) |
| [0045](0045-optional-kleia-server.md) | An optional Kleia server and account | Proposed |
| [0046](0046-rich-markdown-rendering.md) | Rich Markdown rendering: code, math, diagrams | Accepted (amends 0006 in part) |
| [0047](0047-local-web-page-reading.md) | Local web page reading | Accepted |
| [0048](0048-configurable-contamination.md) | Configurable contamination and session approvals in a tainted conversation | Accepted (amends 0005 in part) |
| [0049](0049-kleia-github-client.md) | Kleia's own GitHub OAuth app for GitHub's MCP server | Accepted (amends 0044 in part) |
| [0050](0050-ask-user-full-form-subset.md) | ask_user uses the full form subset | Accepted (amends 0009 in part) |
| [0051](0051-repeated-groups-conditional-fields.md) | Repeated groups and conditional fields in generated forms | Accepted (amends 0009 in part) |
| [0052](0052-conversation-scratchpad.md) | Conversation scratchpad | Accepted |
| [0053](0053-allowlisted-cli-runner.md) | Allowlisted CLI runner and profile format | Superseded by 0086; restated by 0099 (supplements 0003, 0005) |
| [0054](0054-bash-tool-sandbox.md) | Bash tool: sandboxing per OS | Superseded by 0086; restated by 0099 (amends 0025 in part) |
| [0057](0057-provider-choice-per-capability.md) | Provider choice per capability | Accepted (supersedes in part 0014, 0037, 0039; superseded in part by 0065; superseded in part by 0086) |
| [0058](0058-qdrant-knowledge-index.md) | Qdrant as an optional remote knowledge index | Accepted (amends 0014 in part; amended in part by 0064, 0066; superseded in part by 0083; superseded in part by 0086) |
| [0059](0059-sub-agents.md) | Sub-agents | Accepted (completed by 0060, superseded in part by 0061, amended by 0063) |
| [0060](0060-tool-model-usage.md) | Usage of a tool's model calls | Accepted (amended by 0061) |
| [0061](0061-background-sub-agents.md) | Background sub-agents | Accepted (completed by 0062, amended by 0063) |
| [0062](0062-running-sub-agents-in-the-interface.md) | Running sub-agents in the interface | Accepted (completes 0061) |
| [0063](0063-agent-profiles.md) | Agent profiles | Accepted (amends 0059, 0061) |
| [0064](0064-search-scopes.md) | Named search scopes | Accepted (amends 0014, 0058 in part; amended in part by 0066, 0068; superseded in part by 0086) |
| [0065](0065-self-hosted-toolkit.md) | Self-hosted Kleia toolkit | Accepted (supersedes in part 0057; amended in part by 0067; superseded in part by 0084) |
| [0066](0066-local-sources-in-the-index.md) | Local sources in the knowledge index | Accepted (amends 0058, 0064 in part; supersedes in part 0036; amended in part by 0067, 0068) |
| [0067](0067-epub-through-the-toolkit.md) | EPUB through the toolkit | Accepted (amends 0065, 0066 in part; superseded in part by 0084) |
| [0068](0068-email-indexing.md) | Email indexing | Accepted (amends 0064, 0066 in part) |
| [0069](0069-conversation-settings-and-policy-resolution.md) | Conversation settings and policy resolution | Accepted (amends 0005 in part; superseded in part by 0086) |
| [0070](0070-summary-of-commands-to-confirm.md) | Summary of the commands to confirm | Accepted (superseded in part by 0098) |
| [0079](0079-permission-constraints-and-requests.md) | Permission constraints, permission requests and the contaminated-conversation permission | Accepted (amends 0005, 0048, 0069 in part; amended in part by 0085; superseded in part by 0086) |
| [0080](0080-calendar.md) | Calendar | Accepted |
| [0081](0081-contacts.md) | Contacts | Accepted (amends 0048, 0064 in part) |
| [0082](0082-projects.md) | Projects | Superseded by 0086 (amends 0064, 0069, 0079 in part) |
| [0083](0083-qdrant-over-grpc.md) | Qdrant over gRPC | Accepted (supersedes 0058 in part; superseded in part by 0086) |
| [0084](0084-toolkit-gateway-over-grpc.md) | Toolkit gateway over gRPC | Accepted (supersedes 0065, 0067 in part) |
| [0085](0085-email-attachments.md) | Email attachments | Accepted (amends 0021, 0029, 0079 in part) |
| [0086](0086-refocus.md) | Refocus: a core, one default adapter and one alternative per port | Accepted (superseded in part by 0087, 0099; supersedes 0003, 0031–0035, 0053, 0054, 0082; supersedes in part 0004, 0014, 0025, 0057, 0058, 0064, 0069, 0079, 0083) |
| [0087](0087-code-execution.md) | Code execution: Python in WebAssembly, a tool that computes | Accepted (supersedes 0086 in part) |
| [0088](0088-artifacts.md) | Artifacts: files the assistant makes, a viewer for web pages | Accepted |
| [0089](0089-failed-turns-and-resume.md) | Failed turns: a marker in the history, resumed where the turn stopped | Accepted |
| [0090](0090-edit-and-resend.md) | Edit and resend: the history is cut at the edited message | Accepted |
| [0091](0091-forking-a-conversation.md) | Forking a conversation: a copy up to an answer, settings and contamination kept | Accepted |
| [0092](0092-calls-the-user-approved-beforehand.md) | Calls the user approved beforehand in Kleia's own window: no second prompt at "confirm" | Accepted |
| [0093](0093-toolkit-on-a-standalone-vm.md) | The toolkit on a standalone VM: Compose and Caddy, no orchestrator | Accepted |
| [0094](0094-toolkit-vm-idempotent-setup-and-vector-logs.md) | The toolkit VM: an idempotent setup that asks, and logs forwarded by Vector | Accepted |
| [0095](0095-toolkit-vm-behind-nat.md) | The toolkit VM behind a NAT: a public port and the DNS-01 challenge | Accepted |
| [0097](0097-toolkit-gateway-health-route.md) | One HTTP route on the toolkit gateway: GET /health, on its own port | Accepted |
| [0098](0098-light-model.md) | A light model for the core micro-features: a capability, one switch per feature | Accepted (supersedes 0070 in part) |
| [0099](0099-programs-back.md) | Programs back: the CLI runner and a deny-by-default bash | Accepted (supersedes 0086 in part; restates 0053, 0054) |

To add a decision, copy an existing record with the next number.
