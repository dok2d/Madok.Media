-- "Web" videos: files under <video_root>/youtube/<channel>/... belong to a
-- Video → Web subsection, grouped by channel (the directory name).
ALTER TABLE movies ADD COLUMN IF NOT EXISTS is_web boolean NOT NULL DEFAULT false;
ALTER TABLE movies ADD COLUMN IF NOT EXISTS web_channel text;
CREATE INDEX IF NOT EXISTS idx_movies_web ON movies(web_channel) WHERE is_web AND deleted_at IS NULL;
