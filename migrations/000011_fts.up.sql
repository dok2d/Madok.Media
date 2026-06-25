-- ============================================================================
-- FULL-TEXT SEARCH — Stage 01: Database schema
-- Per SPEC §9.2: russian morphology + simple fallback via concatenated tsvector.
-- Uses GENERATED ALWAYS columns (PG ≥ 12) — automatically maintained on INSERT/UPDATE.
-- ============================================================================

-- ── Tracks ────────────────────────────────────────────────────────────────
ALTER TABLE tracks ADD COLUMN IF NOT EXISTS search_tsv
    GENERATED ALWAYS AS (
        to_tsvector('russian', COALESCE(title, '') || ' ' || COALESCE((SELECT name FROM artists WHERE id = artist_id), ''))
        || to_tsvector('simple', COALESCE(title, '') || ' ' || COALESCE(lyrics, ''))
    ) STORED;
CREATE INDEX IF NOT EXISTS idx_tracks_search ON tracks USING GIN (search_tsv);

-- ── Albums ────────────────────────────────────────────────────────────────
ALTER TABLE albums ADD COLUMN IF NOT EXISTS search_tsv
    GENERATED ALWAYS AS (
        to_tsvector('russian', COALESCE(title, '') || ' ' || COALESCE((SELECT name FROM artists WHERE id = artist_id), ''))
    ) STORED;
CREATE INDEX IF NOT EXISTS idx_albums_search ON albums USING GIN (search_tsv);

-- ── Artists ───────────────────────────────────────────────────────────────
ALTER TABLE artists ADD COLUMN IF NOT EXISTS search_tsv
    GENERATED ALWAYS AS (
        to_tsvector('russian', COALESCE(name, '') || ' ' || COALESCE(sort_name, ''))
        || to_tsvector('simple', COALESCE(bio, ''))
    ) STORED;
CREATE INDEX IF NOT EXISTS idx_artists_search ON artists USING GIN (search_tsv);

-- ── Movies ────────────────────────────────────────────────────────────────
ALTER TABLE movies ADD COLUMN IF NOT EXISTS search_tsv
    GENERATED ALWAYS AS (
        to_tsvector('russian', COALESCE(title, ''))
        || to_tsvector('simple', COALESCE(description, ''))
    ) STORED;
CREATE INDEX IF NOT EXISTS idx_movies_search ON movies USING GIN (search_tsv);

-- ── Series ────────────────────────────────────────────────────────────────
ALTER TABLE series ADD COLUMN IF NOT EXISTS search_tsv
    GENERATED ALWAYS AS (
        to_tsvector('russian', COALESCE(title, '') || ' ' || COALESCE(description, ''))
    ) STORED;
CREATE INDEX IF NOT EXISTS idx_series_search ON series USING GIN (search_tsv);

-- ── Episodes ──────────────────────────────────────────────────────────────
ALTER TABLE episodes ADD COLUMN IF NOT EXISTS search_tsv
    GENERATED ALWAYS AS (
        to_tsvector('russian', COALESCE(title, ''))
    ) STORED;
CREATE INDEX IF NOT EXISTS idx_episodes_search ON episodes USING GIN (search_tsv);

