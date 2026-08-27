package storage

const sqliteSchema = `
PRAGMA foreign_keys = ON;
PRAGMA journal_mode = WAL;
PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS batches (
    id TEXT PRIMARY KEY,
    material_category TEXT NOT NULL,
    load_count INTEGER NOT NULL,
    recipe_version TEXT NOT NULL,
    calibration_versions TEXT NOT NULL,
    stage TEXT NOT NULL,
    checkpoint TEXT NOT NULL,
    version INTEGER NOT NULL,
    frozen INTEGER NOT NULL,
    stable_since TEXT,
    pause_reason TEXT NOT NULL,
    terminal_reason TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sample_windows (
    batch_id TEXT NOT NULL REFERENCES batches(id),
    number INTEGER NOT NULL,
    version INTEGER NOT NULL,
    PRIMARY KEY (batch_id, number)
);

CREATE TABLE IF NOT EXISTS samples (
    batch_id TEXT NOT NULL REFERENCES batches(id),
    source TEXT NOT NULL,
    sequence INTEGER NOT NULL,
    window_number INTEGER NOT NULL,
    observed_at TEXT NOT NULL,
    raw_value INTEGER NOT NULL,
    idempotency_key TEXT NOT NULL,
    receipt_version INTEGER NOT NULL,
    receipt_complete INTEGER NOT NULL,
    PRIMARY KEY (batch_id, window_number, source),
    UNIQUE (batch_id, idempotency_key),
    UNIQUE (batch_id, source, sequence),
    FOREIGN KEY (batch_id, window_number) REFERENCES sample_windows(batch_id, number)
);

CREATE INDEX IF NOT EXISTS samples_latest_sequence
ON samples(batch_id, source, sequence DESC);

CREATE TABLE IF NOT EXISTS snapshots (
    batch_id TEXT NOT NULL REFERENCES batches(id),
    stage TEXT NOT NULL,
    body TEXT NOT NULL,
    digest TEXT NOT NULL,
    PRIMARY KEY (batch_id, stage)
);

CREATE TABLE IF NOT EXISTS transitions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    batch_id TEXT NOT NULL REFERENCES batches(id),
    batch_version INTEGER NOT NULL,
    from_stage TEXT NOT NULL,
    to_stage TEXT NOT NULL,
    reason_code TEXT NOT NULL,
    snapshot_digest TEXT NOT NULL,
    window_number INTEGER NOT NULL,
    occurred_at TEXT NOT NULL,
    UNIQUE (batch_id, batch_version)
);

CREATE TABLE IF NOT EXISTS retests (
    batch_id TEXT NOT NULL REFERENCES batches(id),
    point TEXT NOT NULL,
    value INTEGER NOT NULL,
    unit TEXT NOT NULL,
    recorded_at TEXT NOT NULL,
    PRIMARY KEY (batch_id, point)
);

CREATE TABLE IF NOT EXISTS certificates (
    id TEXT PRIMARY KEY,
    batch_id TEXT NOT NULL UNIQUE REFERENCES batches(id),
    digest TEXT NOT NULL,
    issued_at TEXT NOT NULL,
    consumed_at TEXT,
    consume_key TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS events (
    sequence INTEGER PRIMARY KEY AUTOINCREMENT,
    batch_id TEXT NOT NULL REFERENCES batches(id),
    type TEXT NOT NULL,
    occurred_at TEXT NOT NULL,
    data BLOB NOT NULL
);

CREATE INDEX IF NOT EXISTS events_batch_sequence
ON events(batch_id, sequence);
`
