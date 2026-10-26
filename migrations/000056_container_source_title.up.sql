-- Ключ контейнера для сканера — название из пути (source_title), отдельно от
-- отображаемого title. Раньше upsert шёл по title, и переименование тайтла
-- (админка/вручную) ломалось на первом же новом эпизоде: сканер не находил
-- контейнер и создавал рядом дубль со старым названием из имени папки.
ALTER TABLE video_container ADD COLUMN IF NOT EXISTS source_title TEXT;
UPDATE video_container SET source_title = title WHERE source_title IS NULL;
ALTER TABLE video_container ALTER COLUMN source_title SET NOT NULL;
DROP INDEX IF EXISTS uq_video_container;
CREATE UNIQUE INDEX uq_video_container
    ON video_container (section_id, COALESCE(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), source_title);
