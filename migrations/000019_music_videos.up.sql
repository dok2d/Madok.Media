-- Music videos: video files found under the AUDIO root belong to Music, not the
-- Video section. Flagged on the movies table and surfaced via a Music subsection.
ALTER TABLE movies ADD COLUMN IF NOT EXISTS is_music_video boolean NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS idx_movies_music_video ON movies(is_music_video) WHERE deleted_at IS NULL;
