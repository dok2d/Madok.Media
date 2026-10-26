-- Откат возвращает ключ на title; при совпавших после переименования названиях
-- соседей уникальный индекс не создастся — такие тайтлы сначала развести.
DROP INDEX IF EXISTS uq_video_container;
CREATE UNIQUE INDEX uq_video_container
    ON video_container (section_id, COALESCE(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), title);
ALTER TABLE video_container DROP COLUMN IF EXISTS source_title;
