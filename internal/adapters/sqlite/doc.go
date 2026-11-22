// Package sqlite stores conversations, the journal and costs in SQLite.
//
// The driver is modernc.org/sqlite, written in Go: no cgo, cross
// compilation remains possible. Each database has its own versioned migrations, applied
// on opening.
package sqlite
