package sqlite

// migrations de la base principale (conversations, coûts), dans l'ordre.
var migrations = []migration{
	{name: "conversations", sql: `
CREATE TABLE conversations (
	id                 TEXT    PRIMARY KEY,
	title              TEXT    NOT NULL DEFAULT '',
	contaminated       INTEGER NOT NULL DEFAULT 0,
	pinned             INTEGER NOT NULL DEFAULT 0,
	provider           TEXT    NOT NULL DEFAULT '',
	model              TEXT    NOT NULL DEFAULT '',
	summary_text       TEXT,
	summary_covers     INTEGER,
	summary_created_at INTEGER,
	created_at         INTEGER NOT NULL,
	updated_at         INTEGER NOT NULL
);
CREATE INDEX conversations_updated ON conversations (pinned DESC, updated_at DESC);

CREATE TABLE messages (
	conversation_id TEXT    NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
	seq             INTEGER NOT NULL,
	role            TEXT    NOT NULL,
	origin          TEXT    NOT NULL,
	parts           TEXT    NOT NULL,
	body            TEXT    NOT NULL DEFAULT '',
	PRIMARY KEY (conversation_id, seq)
);
`},
}
