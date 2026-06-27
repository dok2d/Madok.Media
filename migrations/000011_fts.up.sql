-- ============================================================================
-- FULL-TEXT SEARCH — Stage 01: Database schema
-- Per SPEC §9.2: russian morphology + simple fallback via concatenated tsvector.
--
-- Same-row sources (artists, movies, series, episodes) use typed
-- `GENERATED ALWAYS AS (...) STORED` columns — the two-arg to_tsvector(regconfig,
-- text) is IMMUTABLE, so this is allowed.
--
-- tracks/albums need the artist NAME, which lives in another table; generated
-- columns may not contain subqueries, so those two are maintained by triggers
-- (on the row itself, and propagated when an artist is renamed).
-- ============================================================================

-- ── Artists (same-row) ──────────────────────────────────────────────────────
ALTER TABLE artists ADD COLUMN IF NOT EXISTS search_tsv tsvector
    GENERATED ALWAYS AS (
        to_tsvector('russian', COALESCE(name, '') || ' ' || COALESCE(sort_name, ''))
        || to_tsvector('simple', COALESCE(bio, ''))
    ) STORED;
CREATE INDEX IF NOT EXISTS idx_artists_search ON artists USING GIN (search_tsv);

-- ── Movies (same-row) ───────────────────────────────────────────────────────
ALTER TABLE movies ADD COLUMN IF NOT EXISTS search_tsv tsvector
    GENERATED ALWAYS AS (
        to_tsvector('russian', COALESCE(title, ''))
        || to_tsvector('simple', COALESCE(description, ''))
    ) STORED;
CREATE INDEX IF NOT EXISTS idx_movies_search ON movies USING GIN (search_tsv);

-- ── Series (same-row) ───────────────────────────────────────────────────────
ALTER TABLE series ADD COLUMN IF NOT EXISTS search_tsv tsvector
    GENERATED ALWAYS AS (
        to_tsvector('russian', COALESCE(title, '') || ' ' || COALESCE(description, ''))
    ) STORED;
CREATE INDEX IF NOT EXISTS idx_series_search ON series USING GIN (search_tsv);

-- ── Episodes (same-row) ─────────────────────────────────────────────────────
ALTER TABLE episodes ADD COLUMN IF NOT EXISTS search_tsv tsvector
    GENERATED ALWAYS AS (
        to_tsvector('russian', COALESCE(title, ''))
    ) STORED;
CREATE INDEX IF NOT EXISTS idx_episodes_search ON episodes USING GIN (search_tsv);

-- ── Tracks (needs artist name → trigger) ────────────────────────────────────
ALTER TABLE tracks ADD COLUMN IF NOT EXISTS search_tsv tsvector;

CREATE OR REPLACE FUNCTION tracks_search_tsv_update() RETURNS trigger AS $$
DECLARE
    aname text;
BEGIN
    SELECT name INTO aname FROM artists WHERE id = NEW.artist_id;
    NEW.search_tsv :=
        to_tsvector('russian', COALESCE(NEW.title, '') || ' ' || COALESCE(aname, ''))
        || to_tsvector('simple', COALESCE(NEW.title, '') || ' ' || COALESCE(NEW.lyrics, ''));
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_tracks_search_tsv ON tracks;
CREATE TRIGGER trg_tracks_search_tsv
    BEFORE INSERT OR UPDATE OF title, lyrics, artist_id ON tracks
    FOR EACH ROW EXECUTE FUNCTION tracks_search_tsv_update();

CREATE INDEX IF NOT EXISTS idx_tracks_search ON tracks USING GIN (search_tsv);

-- ── Albums (needs artist name → trigger) ────────────────────────────────────
ALTER TABLE albums ADD COLUMN IF NOT EXISTS search_tsv tsvector;

CREATE OR REPLACE FUNCTION albums_search_tsv_update() RETURNS trigger AS $$
DECLARE
    aname text;
BEGIN
    SELECT name INTO aname FROM artists WHERE id = NEW.artist_id;
    NEW.search_tsv := to_tsvector('russian', COALESCE(NEW.title, '') || ' ' || COALESCE(aname, ''));
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_albums_search_tsv ON albums;
CREATE TRIGGER trg_albums_search_tsv
    BEFORE INSERT OR UPDATE OF title, artist_id ON albums
    FOR EACH ROW EXECUTE FUNCTION albums_search_tsv_update();

CREATE INDEX IF NOT EXISTS idx_albums_search ON albums USING GIN (search_tsv);

-- ── Propagate artist renames into dependent tracks/albums ───────────────────
CREATE OR REPLACE FUNCTION artists_name_propagate() RETURNS trigger AS $$
BEGIN
    IF NEW.name IS DISTINCT FROM OLD.name THEN
        UPDATE tracks SET search_tsv =
            to_tsvector('russian', COALESCE(title, '') || ' ' || COALESCE(NEW.name, ''))
            || to_tsvector('simple', COALESCE(title, '') || ' ' || COALESCE(lyrics, ''))
            WHERE artist_id = NEW.id;
        UPDATE albums SET search_tsv =
            to_tsvector('russian', COALESCE(title, '') || ' ' || COALESCE(NEW.name, ''))
            WHERE artist_id = NEW.id;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_artists_name_propagate ON artists;
CREATE TRIGGER trg_artists_name_propagate
    AFTER UPDATE OF name ON artists
    FOR EACH ROW EXECUTE FUNCTION artists_name_propagate();
