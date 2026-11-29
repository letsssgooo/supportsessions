ALTER TABLE support_sessions
    ADD COLUMN cancelled_at timestamptz,
    ADD COLUMN cancelled_by_engineer_id text REFERENCES users (id),
    ADD CONSTRAINT support_sessions_cancellation_complete
        CHECK ((cancelled_at IS NULL) = (cancelled_by_engineer_id IS NULL));
