// Package ports declares the domain ports, along with their types. It
// depends on no implementation.
//
//   - models: LLM, Embedder, Transcriber;
//   - security and audit: Approver, Questioner, Journal, Secrets, Incognito;
//   - configuration: Config, with Settings and CapabilityChoice, the
//     provider chosen for a capability (ADR 0057);
//   - storage: ConversationStore, MemoryStore, NoteStore, ScratchpadStore,
//     SkillStore, AttachmentStore, KnowledgeIndex, ToolRunHistory,
//     UsageLedger;
//   - semantic search: KnowledgeFeed, the one seam through which a kind
//     of source other than files reaches the knowledge indexer: Kleia's
//     own content (notes, conversations, memory) and the mail (ADR 0068);
//   - documents: TextExtractor, ImageConverter;
//   - web: WebSearch, WebFetch;
//   - processes and sandboxes: ProcessRunner, BinaryLocator, Sandbox,
//     WasmSandbox, WasmModule, WasmInstance, WasmHost, WasmHostModule,
//     WasmGuest;
//   - Notifier.
//
// Tools have no port: on the domain side, they are Commands built
// by the core (package command), so that no path bypasses security.
package ports
