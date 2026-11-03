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

CREATE TABLE IF NOT EXISTS listing (
    id            INTEGER PRIMARY KEY,
    phone         TEXT NOT NULL,
    source        TEXT NOT NULL,
    house_type    TEXT NOT NULL CHECK (house_type IN ('kost', 'kontrakan')),
    price_min     INTEGER CHECK (price_min > 0),
    price_max     INTEGER CHECK (price_max >= price_min),
    area          TEXT NOT NULL DEFAULT '',
    note          TEXT NOT NULL DEFAULT '',
    url           TEXT NOT NULL DEFAULT '',
    discovered_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS listing_by_phone ON listing (phone, discovered_at);

CREATE TABLE IF NOT EXISTS source_item (
    source      TEXT NOT NULL,
    external_id TEXT NOT NULL,
    outcome     TEXT NOT NULL CHECK (outcome IN ('listing', 'seeker', 'other', 'no_phone', 'unclassified')),
    seen_at     INTEGER NOT NULL,
    PRIMARY KEY (source, external_id)
);

CREATE TABLE IF NOT EXISTS link_listing (
    id            INTEGER PRIMARY KEY,
    source        TEXT NOT NULL,
    external_id   TEXT NOT NULL,
    house_type    TEXT NOT NULL CHECK (house_type IN ('kost', 'kontrakan')),
    price_min     INTEGER CHECK (price_min > 0),
    price_max     INTEGER CHECK (price_max >= price_min),
    area          TEXT NOT NULL DEFAULT '',
    note          TEXT NOT NULL DEFAULT '',
    url           TEXT NOT NULL,
    discovered_at INTEGER NOT NULL,
    done_at       INTEGER,
    UNIQUE (source, external_id)
);
