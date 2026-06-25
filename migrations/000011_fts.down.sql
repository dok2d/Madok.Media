-- Drop indexes first (PG won't drop a column with an auto-created index)
DROP INDEX IF EXISTS idx_episodes_search;
DROP INDEX IF EXISTS idx_series_search;
DROP INDEX IF EXISTS idx_movies_search;
DROP INDEX IF EXISTS idx_artists_search;
DROP INDEX IF EXISTS idx_albums_search;
DROP INDEX IF EXISTS idx_tracks_search;

-- Drop GENERATED columns
ALTER TABLE episodes DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE series   DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE movies   DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE artists  DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE albums   DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE tracks   DROP COLUMN IF EXISTS search_tsv;

