-- Альтернативные названия видеотайтла: участвуют в поиске (морфология и
-- точный режим), но публично не отображаются. Generated-колонку search_tsv
-- нельзя изменить на месте — пересоздаём с alt_titles в обоих словарях.
ALTER TABLE video_item ADD COLUMN IF NOT EXISTS alt_titles TEXT;
ALTER TABLE video_item DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE video_item ADD COLUMN search_tsv tsvector GENERATED ALWAYS AS (
    to_tsvector('russian', COALESCE(title, '') || ' ' || COALESCE(alt_titles, ''))
    || to_tsvector('simple', COALESCE(description, '') || ' ' || COALESCE(alt_titles, ''))
) STORED;
CREATE INDEX IF NOT EXISTS idx_video_item_search ON video_item USING GIN (search_tsv);
