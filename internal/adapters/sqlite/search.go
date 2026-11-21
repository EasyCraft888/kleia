package sqlite

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/easycraft/kleia/internal/ports"
)

// titleWeight multiplie le score d'un titre trouvé : un titre qui correspond
// passe avant un message qui correspond aussi bien.
const titleWeight = 3.0

// Search cherche dans les titres et les messages. Chaque mot de la requête
// doit être présent ; le dernier peut n'être que le début d'un mot (recherche
// au fil de la frappe). Les résultats sont triés par pertinence (BM25), avec
// un extrait du meilleur message. Une requête vide renvoie la liste.
func (s *Store) Search(ctx context.Context, query string) ([]ports.ConversationSummary, error) {
	match := matchExpression(query)
	if match == "" {
		return s.List(ctx)
	}
	rows, err := s.db.QueryContext(ctx, `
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
SELECT c.id, c.title, c.pinned, c.contaminated, c.updated_at, COALESCE(best.snip, '')
FROM best JOIN conversations c ON c.id = best.cid
ORDER BY best.score, c.updated_at DESC
LIMIT 100`, match, titleWeight)
	if err != nil {
		return nil, fmt.Errorf("sqlite : recherche : %w", err)
	}
	return scanSummaries(rows, true)
}

// matchExpression traduit la saisie de l'utilisateur en expression FTS5 sûre :
// chaque mot entre guillemets, le dernier en préfixe. La syntaxe FTS5 de la
// saisie (opérateurs, guillemets) n'est jamais interprétée.
func matchExpression(query string) string {
	words := strings.FieldsFunc(query, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) == 0 {
		return ""
	}
	terms := make([]string, len(words))
	for i, w := range words {
		terms[i] = `"` + w + `"`
	}
	if !strings.HasSuffix(query, " ") {
		terms[len(terms)-1] += "*"
	}
	return strings.Join(terms, " ")
}
