// Package todo is the tasks module: the tools tasks.add, tasks.list,
// tasks.update, tasks.complete and tasks.delete.
//
// The tasks live in one Markdown file (FileName, in the application's data
// folder), readable and editable by hand, one task per line:
//
//   - [ ] Call the notary <!-- id=t7 due=2026-11-30 priority=high -->
//
// Every operation rereads the file, so a hand edit is always seen; the other
// lines (headings, free text, blank lines) are kept as they are, in place.
// Writes are atomic (temporary file, sync, rename).
package todo
