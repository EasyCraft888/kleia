// Package sqlite stocke les conversations, le journal et les coûts dans SQLite.
//
// Le pilote est modernc.org/sqlite, écrit en Go : pas de cgo, la compilation
// croisée reste possible. Chaque base a ses migrations versionnées, appliquées
// à l'ouverture.
package sqlite
