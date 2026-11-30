package sqlite

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.ToolRunHistory = (*Store)(nil)

// toolRunsQuery reads the runs of a tool from the saved messages: its
// tool_call parts, each paired with the tool_result part of the same call
// in the same conversation, kept when the result carries view data ("raw",
// set on success only, ADR 0011). "->" keeps the JSON of args and raw as is.
//
// Call ids repeat within a conversation (a local server that sends none
// gets call_0 on every turn): a result belongs to the call with its id in an
// earlier message, with no other call of that id in between, as the result
// message follows the call message (agent.runTools).
const toolRunsQuery = `
WITH calls AS (
	SELECT m.conversation_id AS cid, m.seq AS seq, p.value ->> '$.id' AS call_id,
		p.value ->> '$.name' AS name, p.value -> '$.args' AS args
	FROM messages m, json_each(m.parts) p
	WHERE p.value ->> '$.type' = 'tool_call'
),
results AS (
	SELECT m.conversation_id AS cid, m.seq AS seq, m.at AS at,
		p.value ->> '$.callId' AS call_id, p.value -> '$.raw' AS raw
	FROM messages m, json_each(m.parts) p
	WHERE p.value ->> '$.type' = 'tool_result' AND p.value ->> '$.raw' IS NOT NULL
)
SELECT c.id, c.title, calls.call_id, COALESCE(calls.args, 'null'), results.raw, results.at
FROM calls
JOIN results ON results.cid = calls.cid AND results.call_id = calls.call_id AND results.seq > calls.seq
JOIN conversations c ON c.id = calls.cid
WHERE calls.name = ?1 AND NOT EXISTS (
	SELECT 1 FROM calls other
	WHERE other.cid = calls.cid AND other.call_id = calls.call_id
		AND other.seq > calls.seq AND other.seq < results.seq
)
ORDER BY results.at DESC, c.id, results.seq DESC
LIMIT ?2`

// ToolRuns implements ports.ToolRunHistory. A limit below 1 finds nothing.
func (store *Store) ToolRuns(ctx context.Context, tool string, limit int) ([]ports.ToolRun, error) {
	if limit < 1 {
		return nil, nil
	}
	rows, err := store.database.QueryContext(ctx, toolRunsQuery, tool, limit)
	if err != nil {
		return nil, fmt.Errorf("sqlite: tool runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.ToolRun
	for rows.Next() {
		var (
			run            ports.ToolRun
			id             string
			arguments, raw string
			timestamp      int64
		)
		if err := rows.Scan(&id, &run.ConversationTitle, &run.CallID, &arguments, &raw, &timestamp); err != nil {
			return nil, fmt.Errorf("sqlite: tool runs: %w", err)
		}
		run.ConversationID, run.At = ports.ConversationID(id), fromUnixNano(timestamp)
		run.Args, run.Data = json.RawMessage(arguments), json.RawMessage(raw)
		out = append(out, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: tool runs: %w", err)
	}
	return out, nil
}
