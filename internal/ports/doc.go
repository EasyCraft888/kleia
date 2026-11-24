// Package ports declares the domain ports: LLM, Approver,
// ConversationStore, Journal, Secrets, Config, Notifier, Questioner,
// UsageLedger, WebSearch, Embedder, KnowledgeIndex, ScheduleStore and
// JobStore, along with their types. It depends on no implementation.
//
// ScheduleStore and JobStore grow with epic E22: E22-4 adds
// ScheduleStore.CancelByConversation (a deleted conversation's agent
// schedules) and JobStore.Release (a job back in the queue while its
// conversation is busy).
//
// Tools have no port: on the domain side, they are Commands built
// by the core (package command), so that no path bypasses security.
package ports
