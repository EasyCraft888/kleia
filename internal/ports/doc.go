// Package ports declares the domain ports, along with their types. It
// depends on no implementation.
//
//   - models: LLM, Embedder, Transcriber, TranscriptionModels;
//   - security and audit: Approver, Questioner, Journal, Secrets, Incognito;
//   - configuration: Config, with Settings and CapabilityChoice, the
//     provider chosen for a capability (ADR 0057);
//   - storage: ConversationStore, MemoryStore, NoteStore, ScratchpadStore,
//     SkillStore, AttachmentStore, KnowledgeIndex, ToolRunHistory,
//     UsageLedger;
//   - documents: TextExtractor, ImageConverter, PDFReader, OCR;
//   - web: WebSearch, WebFetch;
//   - processes and sandboxes: ProcessRunner, BinaryLocator, Sandbox,
//     WasmSandbox, WasmModule, WasmInstance, WasmHost, WasmHostModule,
//     WasmGuest;
//   - Notifier.
//
// Tools have no port: on the domain side, they are Commands built
// by the core (package command), so that no path bypasses security.
package ports
