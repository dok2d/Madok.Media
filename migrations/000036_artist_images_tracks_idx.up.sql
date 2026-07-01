-- Artist images: fetched from Deezer into the cover cache (keyed by artist id),
-- has_image flips when variants are generated; image_fetched_at throttles
-- retries for artists the source doesn't know.
ALTER TABLE artists ADD COLUMN IF NOT EXISTS has_image BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE artists ADD COLUMN IF NOT EXISTS image_fetched_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_artists_noimage ON artists(image_fetched_at NULLS FIRST)
  WHERE has_image = false;

-- "Все треки" sorted by recently_added had no usable index (full scan + sort).
CREATE INDEX IF NOT EXISTS idx_tracks_created_active ON tracks(created_at)
  WHERE deleted_at IS NULL AND section_id IS NULL;
