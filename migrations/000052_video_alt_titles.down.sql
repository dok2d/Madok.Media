ALTER TABLE video_item DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE video_item DROP COLUMN IF EXISTS alt_titles;
ALTER TABLE video_item ADD COLUMN search_tsv tsvector GENERATED ALWAYS AS (
    to_tsvector('russian', COALESCE(title, ''))
    || to_tsvector('simple', COALESCE(description, ''))
) STORED;
CREATE INDEX IF NOT EXISTS idx_video_item_search ON video_item USING GIN (search_tsv);
