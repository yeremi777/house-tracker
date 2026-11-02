CREATE TABLE IF NOT EXISTS contact (
    phone           TEXT PRIMARY KEY,
    name            TEXT NOT NULL DEFAULT '',
    house_type      TEXT NOT NULL CHECK (house_type IN ('kost', 'kontrakan')),
    status          TEXT NOT NULL CHECK (status IN ('queued', 'sending', 'sent', 'not_on_wa', 'skipped_existing_chat')),
    queued_at       INTEGER NOT NULL,
    opener_sent_at  INTEGER,
    last_alerted_at INTEGER
);

CREATE INDEX IF NOT EXISTS contact_queue ON contact (status, queued_at);

CREATE TABLE IF NOT EXISTS known_chat (
    phone TEXT PRIMARY KEY
);

CREATE TABLE IF NOT EXISTS message (
    id        TEXT PRIMARY KEY,
    phone     TEXT NOT NULL REFERENCES contact (phone),
    direction TEXT NOT NULL CHECK (direction IN ('in', 'out')),
    body      TEXT NOT NULL,
    at        INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS message_by_contact ON message (phone, at);

CREATE TABLE IF NOT EXISTS location (
    id         INTEGER PRIMARY KEY,
    phone      TEXT NOT NULL REFERENCES contact (phone),
    message_id TEXT NOT NULL REFERENCES message (id),
    lat        REAL,
    lng        REAL,
    maps_url   TEXT NOT NULL DEFAULT ''
);
