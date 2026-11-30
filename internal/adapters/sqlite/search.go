package sqlite

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/easycraft/kleia/internal/ports"
)

// titleWeight multiplies the score of a matching title: a title that matches
// ranks ahead of a message that matches equally well.
const titleWeight = 3.0

// Search searches titles and messages. Every word of the query
// must be present; the last one may be only the start of a word (search
// as you type). Results are sorted by relevance (BM25), with
// an excerpt of the best message. An empty query returns the list.
func (store *Store) Search(ctx context.Context, query string) ([]ports.ConversationSummary, error) {
	match := matchExpression(query)
	if match == "" {
		return store.List(ctx)
	}
	rows, err := store.database.QueryContext(ctx, `
WITH hits AS (
	SELECT c.id AS cid, bm25(conversations_fts) * ?2 AS score, '' AS snip
	FROM conversations_fts JOIN conversations c ON c.rowid = conversations_fts.rowid
	WHERE conversations_fts MATCH ?1
	UNION ALL
	SELECT m.conversation_id, bm25(messages_fts), snippet(messages_fts, 0, '', '', '…', 12)
	FROM messages_fts JOIN messages m ON m.rowid = messages_fts.rowid
	WHERE messages_fts MATCH ?1
),
best AS (
	SELECT cid, MIN(score) AS score,
		(SELECT h2.snip FROM hits h2 WHERE h2.cid = hits.cid AND h2.snip <> '' ORDER BY h2.score LIMIT 1) AS snip
	FROM hits GROUP BY cid
)
SELECT c.id, c.title, c.pinned, c.contaminated, c.incognito, c.updated_at, COALESCE(s.project, ''), COALESCE(best.snip, '')
FROM best JOIN conversations c ON c.id = best.cid
LEFT JOIN conversation_settings s ON s.conversation_id = c.id
ORDER BY best.score, c.updated_at DESC
LIMIT 100`, match, titleWeight)
	if err != nil {
		return nil, fmt.Errorf("sqlite: recherche: %w", err)
	}
	return scanSummaries(rows, true)
}

// matchExpression turns the user's input into a safe FTS5 expression:
// each word quoted, the last one as a prefix. The FTS5 syntax of the
// input (operators, quotes) is never interpreted.
func matchExpression(query string) string {
	words := strings.FieldsFunc(query, func(character rune) bool { return !unicode.IsLetter(character) && !unicode.IsDigit(character) })
	if len(words) == 0 {
		return ""
	}
	terms := make([]string, len(words))
	for i, word := range words {
		terms[i] = `"` + word + `"`
	}
	if !strings.HasSuffix(query, " ") {
		terms[len(terms)-1] += "*"
	}
	return strings.Join(terms, " ")
}
