package wails

// Events of the semantic search (E16).
const (
	// KnowledgeProgressEvent carries the indexer's progress
	// (knowledge.Progress) at every change.
	KnowledgeProgressEvent = "knowledge:progress"
	// KnowledgeModelEvent carries the download of the local model
	// (embedmodel.Progress: done and total bytes).
	KnowledgeModelEvent = "knowledge:model"
)
