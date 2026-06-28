DROP INDEX IF EXISTS idx_movies_music_video;
ALTER TABLE movies DROP COLUMN IF EXISTS is_music_video;
