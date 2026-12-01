-- Chat threads and messages for the field diagnostic UI.
-- Run while connected to database agri (pgAdmin Query Tool or: python -m agri init-db).

CREATE TABLE IF NOT EXISTS chat_threads (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL DEFAULT 'New chat',
    parcel_id TEXT REFERENCES parcels (id) ON DELETE SET NULL,
    parcel_label TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS chat_threads_updated_idx
    ON chat_threads (updated_at DESC);

CREATE TABLE IF NOT EXISTS chat_messages (
    id TEXT PRIMARY KEY,
    thread_id TEXT NOT NULL REFERENCES chat_threads (id) ON DELETE CASCADE,
    role TEXT NOT NULL,
    kind TEXT,
    body TEXT,
    answer JSONB,
    position INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS chat_messages_thread_pos_idx
    ON chat_messages (thread_id, position);
