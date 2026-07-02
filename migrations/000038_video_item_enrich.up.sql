-- TMDB enrichment now targets the live video_item table (movies is legacy/
-- drained since 000031); it needs the same least-recently-attempted rotation
-- column that tracks/movies got in 000034.
ALTER TABLE video_item ADD COLUMN IF NOT EXISTS enrich_attempted_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_video_item_enrich
  ON video_item(enrich_attempted_at NULLS FIRST)
  WHERE deleted_at IS NULL AND (description IS NULL OR poster_path IS NULL);
