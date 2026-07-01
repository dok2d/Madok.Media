DROP INDEX IF EXISTS idx_tracks_created_active;
DROP INDEX IF EXISTS idx_artists_noimage;
ALTER TABLE artists DROP COLUMN IF EXISTS image_fetched_at;
ALTER TABLE artists DROP COLUMN IF EXISTS has_image;
