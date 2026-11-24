// Package ports declares the domain ports: LLM, Approver,
// ConversationStore, Journal, Secrets, Config, Notifier, Questioner,
// UsageLedger, WebSearch, Embedder, KnowledgeIndex, ScheduleStore and
// JobStore, along with their types. It depends on no implementation.
//
// Tools have no port: on the domain side, they are Commands built
// by the core (package command), so that no path bypasses security.
package ports
