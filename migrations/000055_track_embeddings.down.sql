DROP INDEX IF EXISTS idx_tracks_ml_pending;
ALTER TABLE tracks
    DROP COLUMN IF EXISTS ml_tags,
    DROP COLUMN IF EXISTS ml_analyzed_at;
DROP TABLE IF EXISTS track_embeddings;
