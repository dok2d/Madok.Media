-- Custom franchise posters (uploaded by an admin; stored in the cover cache
-- keyed by the franchise id). Without one, listings fall back to the earliest
-- member's poster.
ALTER TABLE franchises ADD COLUMN IF NOT EXISTS has_poster BOOLEAN NOT NULL DEFAULT false;
