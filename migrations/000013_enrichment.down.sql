DROP INDEX IF EXISTS idx_tracks_unidentified;
ALTER TABLE albums DROP COLUMN IF EXISTS description;
ALTER TABLE tracks DROP COLUMN IF EXISTS is_identified;
