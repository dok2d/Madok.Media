-- Franchises v2: the live video catalog is video_item (movies table is
-- legacy/drained), so franchise membership must live there. 000042 targeted
-- movies and is kept as-is (already applied); this adds the real column.
ALTER TABLE video_item ADD COLUMN IF NOT EXISTS franchise_id UUID REFERENCES franchises(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_video_item_franchise ON video_item (franchise_id) WHERE franchise_id IS NOT NULL;
