package sqlite

// migrations of the main database (conversations, costs), in order.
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
	{name: "recherche plein texte", sql: `
-- Index plein texte des titres et des messages, sans accents ni casse :
-- "comite" finds "Comité". The index tables do not store the text
-- (external content) and are kept up to date by triggers.
CREATE VIRTUAL TABLE conversations_fts USING fts5(
	title, content = 'conversations', content_rowid = 'rowid', tokenize = 'unicode61 remove_diacritics 2'
);
CREATE VIRTUAL TABLE messages_fts USING fts5(
	body, content = 'messages', content_rowid = 'rowid', tokenize = 'unicode61 remove_diacritics 2'
);

CREATE TRIGGER conversations_fts_insert AFTER INSERT ON conversations BEGIN
	INSERT INTO conversations_fts (rowid, title) VALUES (new.rowid, new.title);
END;
CREATE TRIGGER conversations_fts_delete AFTER DELETE ON conversations BEGIN
	INSERT INTO conversations_fts (conversations_fts, rowid, title) VALUES ('delete', old.rowid, old.title);
END;
CREATE TRIGGER conversations_fts_update AFTER UPDATE OF title ON conversations BEGIN
	INSERT INTO conversations_fts (conversations_fts, rowid, title) VALUES ('delete', old.rowid, old.title);
	INSERT INTO conversations_fts (rowid, title) VALUES (new.rowid, new.title);
END;

CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
	INSERT INTO messages_fts (rowid, body) VALUES (new.rowid, new.body);
END;
CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
	INSERT INTO messages_fts (messages_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
END;
CREATE TRIGGER messages_fts_update AFTER UPDATE OF body ON messages BEGIN
	INSERT INTO messages_fts (messages_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
	INSERT INTO messages_fts (rowid, body) VALUES (new.rowid, new.body);
END;

INSERT INTO conversations_fts (conversations_fts) VALUES ('rebuild');
INSERT INTO messages_fts (messages_fts) VALUES ('rebuild');
`},
	{name: "consommation", sql: `
CREATE TABLE usage (
	id            INTEGER PRIMARY KEY,
	at            INTEGER NOT NULL,
	day           TEXT    NOT NULL, -- YYYY-MM-DD, local time of the exchange
	conversation  TEXT    NOT NULL DEFAULT '',
	provider      TEXT    NOT NULL,
	model         TEXT    NOT NULL,
	local         INTEGER NOT NULL DEFAULT 0,
	input_tokens  INTEGER NOT NULL,
	output_tokens INTEGER NOT NULL,
	cost          REAL    NOT NULL,
	priced        INTEGER NOT NULL
);
CREATE INDEX usage_at ON usage (at);
CREATE INDEX usage_conversation ON usage (conversation);
`},
	{name: "message time", sql: `
ALTER TABLE messages ADD COLUMN at INTEGER NOT NULL DEFAULT 0;
`},
	{name: "message usage", sql: `
-- Usage and cost of the model call that produced the message (JSON), computed
-- at the time of the exchange; NULL for older messages.
ALTER TABLE messages ADD COLUMN usage TEXT;
`},
	{name: "memories", sql: `
-- Memories of the memory module (E9-4): one row per distinct text. The
-- full-text index finds them whatever their case and accents; it does not
-- store the text (external content) and triggers keep it up to date.
CREATE TABLE memories (
	id         INTEGER PRIMARY KEY,
	text       TEXT    NOT NULL UNIQUE,
	created_at INTEGER NOT NULL
);
CREATE VIRTUAL TABLE memories_fts USING fts5(
	text, content = 'memories', content_rowid = 'id', tokenize = 'unicode61 remove_diacritics 2'
);
CREATE TRIGGER memories_fts_insert AFTER INSERT ON memories BEGIN
	INSERT INTO memories_fts (rowid, text) VALUES (new.id, new.text);
END;
CREATE TRIGGER memories_fts_delete AFTER DELETE ON memories BEGIN
	INSERT INTO memories_fts (memories_fts, rowid, text) VALUES ('delete', old.id, old.text);
END;
`},
	{name: "scratchpads", sql: `
-- Scratchpad of a conversation (ADR 0052): the model's working document. No
-- full-text index, so no search reads it; it goes with its conversation.
CREATE TABLE scratchpads (
	conversation_id TEXT    PRIMARY KEY REFERENCES conversations (id) ON DELETE CASCADE,
	content         TEXT    NOT NULL,
	updated_at      INTEGER NOT NULL
);
`},
	{name: "conversation incognito", sql: `
-- A conversation created with incognito on and kept by the History switch
-- off: never indexed (ADR 0066).
ALTER TABLE conversations ADD COLUMN incognito INTEGER NOT NULL DEFAULT 0;
`},
	{name: "conversation settings", sql: `
-- Settings the user set for one conversation (ADR 0069): a copy of their
-- permission rules taken at creation (JSON array of {pattern, level}) and
-- the conversation's own instructions. A conversation without a row follows
-- the user's current defaults. It goes with its conversation.
CREATE TABLE conversation_settings (
	conversation_id TEXT    PRIMARY KEY REFERENCES conversations (id) ON DELETE CASCADE,
	permissions     TEXT    NOT NULL,
	instructions    TEXT    NOT NULL,
	updated_at      INTEGER NOT NULL
);
`},
	{name: "conversation scope", sql: `
-- The search scope a conversation chose (E26-8): a scope id, '' for the
-- default scope.
ALTER TABLE conversation_settings ADD COLUMN scope TEXT NOT NULL DEFAULT '';
`},
	{name: "conversation contaminated grants", sql: `
-- The dedicated grants of contaminated conversations the conversation holds
-- (ADR 0079): JSON array of {tool, constraints}.
ALTER TABLE conversation_settings ADD COLUMN contaminated_grants TEXT NOT NULL DEFAULT '[]';
`},
	// Version 12 (E30-2): the whole projects table, every column of every
	// ticket of E30, so that no other ticket touches its schema (ADR 0082).
	{name: "projects", sql: `
-- Projects (ADR 0082): settings shared by their conversations. JSON columns
-- hold PermissionRule, Grant and folder arrays.
CREATE TABLE projects (
	id                  TEXT    PRIMARY KEY,
	name                TEXT    NOT NULL,
	archived            INTEGER NOT NULL DEFAULT 0,
	permissions         TEXT    NOT NULL DEFAULT '[]',
	contaminated_grants TEXT    NOT NULL DEFAULT '[]',
	scope               TEXT    NOT NULL DEFAULT '',
	folders             TEXT    NOT NULL DEFAULT '[]',
	instructions        TEXT    NOT NULL DEFAULT '',
	provider            TEXT    NOT NULL DEFAULT '',
	model               TEXT    NOT NULL DEFAULT '',
	created_at          INTEGER NOT NULL,
	updated_at          INTEGER NOT NULL
);
-- The project a conversation belongs to, '' for none.
ALTER TABLE conversation_settings ADD COLUMN project TEXT NOT NULL DEFAULT '';
CREATE INDEX conversation_settings_project ON conversation_settings (project) WHERE project <> '';
`},
	// Version 13 (E30-7): memories attached to a project (ADR 0082).
	{name: "memory project", sql: `
-- A memory is attached to a project, '' for none: the same fact may live in
-- two projects, so the text is unique within a project. The table is
-- rebuilt with its ids; the full-text index and its triggers with it.
DROP TRIGGER memories_fts_insert;
DROP TRIGGER memories_fts_delete;
DROP TABLE memories_fts;
CREATE TABLE memories_new (
	id         INTEGER PRIMARY KEY,
	text       TEXT    NOT NULL,
	created_at INTEGER NOT NULL,
	project    TEXT    NOT NULL DEFAULT '',
	UNIQUE (project, text)
);
INSERT INTO memories_new (id, text, created_at) SELECT id, text, created_at FROM memories;
DROP TABLE memories;
ALTER TABLE memories_new RENAME TO memories;
CREATE VIRTUAL TABLE memories_fts USING fts5(
	text, content = 'memories', content_rowid = 'id', tokenize = 'unicode61 remove_diacritics 2'
);
CREATE TRIGGER memories_fts_insert AFTER INSERT ON memories BEGIN
	INSERT INTO memories_fts (rowid, text) VALUES (new.id, new.text);
END;
CREATE TRIGGER memories_fts_delete AFTER DELETE ON memories BEGIN
	INSERT INTO memories_fts (memories_fts, rowid, text) VALUES ('delete', old.id, old.text);
END;
INSERT INTO memories_fts (memories_fts) VALUES ('rebuild');
`},
	// Version 14 (E47-15): projects are removed (ADR 0086). Irreversible.
	{name: "no projects", sql: `
-- Memories become global: the text is unique again. The same text in two
-- projects becomes one memory, the one with the lowest id (the oldest).
-- The table is rebuilt with its ids; the full-text index and its triggers
-- with it.
DROP TRIGGER memories_fts_insert;
DROP TRIGGER memories_fts_delete;
DROP TABLE memories_fts;
CREATE TABLE memories_new (
	id         INTEGER PRIMARY KEY,
	text       TEXT    NOT NULL UNIQUE,
	created_at INTEGER NOT NULL
);
INSERT INTO memories_new (id, text, created_at)
SELECT id, text, created_at FROM memories WHERE id IN (SELECT MIN(id) FROM memories GROUP BY text);
DROP TABLE memories;
ALTER TABLE memories_new RENAME TO memories;
CREATE VIRTUAL TABLE memories_fts USING fts5(
	text, content = 'memories', content_rowid = 'id', tokenize = 'unicode61 remove_diacritics 2'
);
CREATE TRIGGER memories_fts_insert AFTER INSERT ON memories BEGIN
	INSERT INTO memories_fts (rowid, text) VALUES (new.id, new.text);
END;
CREATE TRIGGER memories_fts_delete AFTER DELETE ON memories BEGIN
	INSERT INTO memories_fts (memories_fts, rowid, text) VALUES ('delete', old.id, old.text);
END;
INSERT INTO memories_fts (memories_fts) VALUES ('rebuild');
-- A conversation that was in a project stays, as an ordinary conversation:
-- only the link goes. The projects go with their name, rules, grants,
-- scope, folders, instructions and model.
DROP INDEX conversation_settings_project;
ALTER TABLE conversation_settings DROP COLUMN project;
DROP TABLE projects;
`},
	// Version 15 (F7-2): the records of the artifacts (ADR 0088).
	{name: "artifacts", sql: `
-- The record of a file the assistant made (ADR 0088): where it is, its kind,
-- the conversation that wrote it, the SHA-256 of what Kleia last wrote and
-- whether that conversation was contaminated. No foreign key: a first
-- message's tool call may run before its conversation is saved. Delete
-- removes a conversation's records itself; the files stay.
CREATE TABLE artifacts (
	id              TEXT    PRIMARY KEY,
	path            TEXT    NOT NULL,
	kind            TEXT    NOT NULL,
	conversation_id TEXT    NOT NULL,
	hash            TEXT    NOT NULL,
	contaminated    INTEGER NOT NULL DEFAULT 0,
	created_at      INTEGER NOT NULL,
	updated_at      INTEGER NOT NULL
);
CREATE INDEX artifacts_path ON artifacts (path);
CREATE INDEX artifacts_conversation ON artifacts (conversation_id);
`},
	// Version 16 (F7-5): the hosts a page may read from (ADR 0088).
	{name: "artifact hosts", sql: `
-- The hosts the user allowed a page to read from, for good: bound to the
-- SHA-256 of the page's content, so a changed page asks again. Only for a
-- page of clean origin whose content matches its record.
CREATE TABLE artifact_hosts (
	hash       TEXT    NOT NULL,
	host       TEXT    NOT NULL,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (hash, host)
);
`},
	// Version 17 (F7-12): what a page may read from beyond an opening is a
	// permission rule of the user, bounded by domains (ADR 0088, ADR 0079);
	// the hosts pages remembered are not converted.
	{name: "drop artifact hosts", sql: `
DROP TABLE IF EXISTS artifact_hosts;
`},
	// Version 18 (F15-5): whether the user chose the title; a generated
	// title never replaces it. The conversations already there: not chosen.
	{name: "title by user", sql: `
ALTER TABLE conversations ADD COLUMN title_by_user INTEGER NOT NULL DEFAULT 0;
`},
}
