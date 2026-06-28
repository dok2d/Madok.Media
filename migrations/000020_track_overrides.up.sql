-- Manual metadata overrides for tracks. Media files may be read-only, so admin
-- edits are stored here (like covers) instead of being written back to disk; the
-- catalog COALESCEs override over the scanned value. Re-scans only touch the
-- tracks table, so overrides survive.
CREATE TABLE IF NOT EXISTS track_overrides (
    track_id   UUID PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
    title      TEXT,
    artist     TEXT,
    album      TEXT,
    genre      TEXT,
    year       INTEGER,
    track_no   INTEGER,
    disc_no    INTEGER,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
