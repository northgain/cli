-- The newest conversation OpenCode saved, one JSON object a line, after a line holding how many bytes it leaves out.
-- An assistant's message keeps its content in session_part, or in its own content list, as OpenCode's search index reads it.
-- A /btw side thread is a session of its own, marked in its metadata, and never the conversation.
WITH newest AS (
	SELECT id FROM session_v2
	WHERE parent_id IS NULL
		AND CASE WHEN json_valid(metadata) THEN json_type(metadata, '$."$opencode_experimental_side"') END IS NOT 'true'
	ORDER BY time_updated DESC LIMIT 1
),
items AS (
	SELECT m.id || '/-1' AS id, m.seq AS seq, -1 AS k, 'user' AS kind, m.data AS data
	FROM session_message AS m JOIN newest ON m.session_id = newest.id
	WHERE m.type = 'user' AND json_valid(m.data)
	UNION ALL
	SELECT m.id || '/' || p.ordinal, m.seq, p.ordinal, p.type, p.data
	FROM session_message AS m JOIN newest ON m.session_id = newest.id JOIN session_part AS p ON p.message_id = m.id
	WHERE m.type = 'assistant' AND json_valid(p.data)
	UNION ALL
	SELECT m.id || '/' || c.key, m.seq, c.key, json_extract(c.value, '$.type'), c.value
	FROM session_message AS m JOIN newest ON m.session_id = newest.id, json_each(m.data, '$.content') AS c
	WHERE m.type = 'assistant' AND json_valid(m.data)
),
lines AS (
	SELECT seq, k, CASE kind
		WHEN 'user' THEN json_object('id', id, 'speaker', 'person', 'text', json_extract(data, '$.text'))
		WHEN 'text' THEN json_object('id', id, 'speaker', 'agent', 'text', json_extract(data, '$.text'))
		ELSE json_object('id', id, 'tool', json_extract(data, '$.name'), 'input', json_extract(data, '$.state.input'),
			'output', (SELECT group_concat(json_extract(o.value, '$.text'), char(10))
				FROM json_each(data, '$.state.content') AS o WHERE json_extract(o.value, '$.type') = 'text'))
	END AS line
	FROM items WHERE kind IN ('user', 'text', 'tool')
),
sized AS (
	SELECT seq, k, line, sum(length(CAST(line AS BLOB)) + 1) OVER (ORDER BY seq DESC, k DESC) AS total FROM lines
)
SELECT line FROM (
	SELECT 0 AS o, 0 AS seq, 0 AS k, CAST(coalesce(sum(length(CAST(line AS BLOB)) + 1), 0) AS TEXT) AS line
	FROM sized WHERE total > @most
	UNION ALL
	SELECT 1, seq, k, line FROM sized WHERE total <= @most
) ORDER BY o, seq, k;
