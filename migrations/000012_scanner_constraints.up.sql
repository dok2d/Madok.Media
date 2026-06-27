-- ============================================================================
-- Scanner support constraints — Stage 03 prerequisites
-- The scanner upserts artists/albums/series/failed_files; these need real
-- unique targets for ON CONFLICT to dedupe instead of inserting duplicates.
-- ============================================================================

CREATE UNIQUE INDEX IF NOT EXISTS uq_artists_name        ON artists(name);
CREATE UNIQUE INDEX IF NOT EXISTS uq_albums_artist_title ON albums(artist_id, title);
CREATE UNIQUE INDEX IF NOT EXISTS uq_series_title        ON series(title);
CREATE UNIQUE INDEX IF NOT EXISTS uq_failed_files_path   ON failed_files(path);

-- Invite links default to a 2-day TTL (SPEC §7); the app may still set it explicitly.
ALTER TABLE invites ALTER COLUMN expires_at SET DEFAULT (now() + interval '2 days');

-- scan_state: track last update and ensure the singleton row exists.
ALTER TABLE scan_state ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now();
INSERT INTO scan_state (id) VALUES (1) ON CONFLICT (id) DO NOTHING;
