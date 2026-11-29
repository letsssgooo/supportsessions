CREATE TABLE support_sessions (
    ticket_id bigint PRIMARY KEY REFERENCES tickets (id),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    confirmed_at timestamptz NOT NULL,
    confirmed_by_engineer_id text NOT NULL REFERENCES users (id),
    CHECK (starts_at < ends_at)
);
