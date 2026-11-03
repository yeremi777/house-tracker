CREATE TABLE IF NOT EXISTS contact (
    phone           TEXT PRIMARY KEY,
    name            TEXT NOT NULL DEFAULT '',
    house_type      TEXT NOT NULL CHECK (house_type IN ('kost', 'kontrakan')),
    status          TEXT NOT NULL CHECK (status IN ('queued', 'sending', 'sent', 'not_on_wa', 'skipped_existing_chat')),
    reached_by      TEXT NOT NULL DEFAULT 'tracker' CHECK (reached_by IN ('tracker', 'you')),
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

CREATE TABLE IF NOT EXISTS chat_message (
    id        TEXT PRIMARY KEY,
    phone     TEXT NOT NULL,
    direction TEXT NOT NULL CHECK (direction IN ('in', 'out')),
    body      TEXT NOT NULL,
    push_name TEXT NOT NULL DEFAULT '',
    lat       REAL,
    lng       REAL,
    at        INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS chat_message_by_phone ON chat_message (phone, at);

CREATE TABLE IF NOT EXISTS location (
    id         INTEGER PRIMARY KEY,
    phone      TEXT NOT NULL REFERENCES contact (phone),
    message_id TEXT NOT NULL REFERENCES message (id),
    lat        REAL,
    lng        REAL,
    maps_url   TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS listing (
    id            INTEGER PRIMARY KEY,
    phone         TEXT,
    source        TEXT NOT NULL,
    external_id   TEXT,
    house_type    TEXT NOT NULL CHECK (house_type IN ('kost', 'kontrakan')),
    price         INTEGER CHECK (price > 0),
    area          TEXT NOT NULL DEFAULT '',
    note          TEXT NOT NULL DEFAULT '',
    url           TEXT NOT NULL DEFAULT '',
    discovered_at INTEGER NOT NULL,
    done_at       INTEGER,
    CHECK (phone IS NOT NULL OR url <> ''),
    UNIQUE (source, external_id)
);

CREATE INDEX IF NOT EXISTS listing_by_phone ON listing (phone, discovered_at);

CREATE TABLE IF NOT EXISTS source_switch (
    source      TEXT PRIMARY KEY,
    switched_on INTEGER NOT NULL CHECK (switched_on IN (0, 1))
);

CREATE TABLE IF NOT EXISTS source_fetch (
    source     TEXT NOT NULL,
    cursor     TEXT NOT NULL,
    fetched_at INTEGER NOT NULL,
    PRIMARY KEY (source, cursor)
);

CREATE TABLE IF NOT EXISTS skipped_number (
    phone      TEXT PRIMARY KEY,
    skipped_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS source_item (
    source      TEXT NOT NULL,
    external_id TEXT NOT NULL,
    outcome     TEXT NOT NULL CHECK (outcome IN ('listing', 'seeker', 'other', 'no_phone', 'unclassified')),
    seen_at     INTEGER NOT NULL,
    PRIMARY KEY (source, external_id)
);

CREATE TABLE IF NOT EXISTS post_text (
    fingerprint   TEXT PRIMARY KEY,
    outcome       TEXT NOT NULL,
    first_seen_at INTEGER NOT NULL
);
