DROP INDEX IF EXISTS idx_video_item_enrich;
ALTER TABLE video_item DROP COLUMN IF EXISTS enrich_attempted_at;
