ALTER TABLE support_sessions ADD COLUMN id bigint;
UPDATE support_sessions SET id = ticket_id;
ALTER TABLE support_sessions ALTER COLUMN id SET NOT NULL;
ALTER TABLE support_sessions ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY;
ALTER TABLE support_sessions DROP CONSTRAINT support_sessions_pkey;
ALTER TABLE support_sessions ADD PRIMARY KEY (id);

SELECT setval(pg_get_serial_sequence('support_sessions', 'id'), COALESCE(MAX(id), 0) + 1, false)
FROM support_sessions;

CREATE INDEX support_sessions_ticket_history_idx ON support_sessions (ticket_id, id DESC);
CREATE UNIQUE INDEX support_sessions_active_ticket_idx ON support_sessions (ticket_id)
WHERE cancelled_at IS NULL;

UPDATE tickets AS t
SET status = 'NEW', assigned_engineer_id = NULL
FROM support_sessions AS s
WHERE s.ticket_id = t.id AND s.cancelled_at IS NOT NULL
  AND t.status = 'IN_PROGRESS' AND t.deleted_at IS NULL
  AND t.assigned_engineer_id = s.cancelled_by_engineer_id;
