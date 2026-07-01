DROP INDEX IF EXISTS idx_tracks_title_active;
DROP INDEX IF EXISTS idx_video_item_hash_head;
DROP INDEX IF EXISTS idx_video_item_title_trgm;
CREATE UNIQUE INDEX IF NOT EXISTS uq_albums_artist_title ON albums(artist_id, title);
DROP INDEX IF EXISTS uq_albums_artist_title_ns;
DROP INDEX IF EXISTS idx_tracks_enrich;
ALTER TABLE tracks DROP COLUMN IF EXISTS enrich_attempted_at;
ALTER TABLE movies DROP COLUMN IF EXISTS enrich_attempted_at;
