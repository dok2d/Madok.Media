-- Drop triggers and their functions first.
DROP TRIGGER IF EXISTS trg_artists_name_propagate ON artists;
DROP TRIGGER IF EXISTS trg_albums_search_tsv ON albums;
DROP TRIGGER IF EXISTS trg_tracks_search_tsv ON tracks;
DROP FUNCTION IF EXISTS artists_name_propagate();
DROP FUNCTION IF EXISTS albums_search_tsv_update();
DROP FUNCTION IF EXISTS tracks_search_tsv_update();

-- Drop GIN indexes.
DROP INDEX IF EXISTS idx_episodes_search;
DROP INDEX IF EXISTS idx_series_search;
DROP INDEX IF EXISTS idx_movies_search;
DROP INDEX IF EXISTS idx_artists_search;
DROP INDEX IF EXISTS idx_albums_search;
DROP INDEX IF EXISTS idx_tracks_search;

-- Drop the search columns (generated and trigger-maintained alike).
ALTER TABLE episodes DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE series   DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE movies   DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE artists  DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE albums   DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE tracks   DROP COLUMN IF EXISTS search_tsv;
