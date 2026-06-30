-- Data migration is not cleanly reversible. The auto-created sections and the
-- migrated video_item/video_container rows can be removed manually if needed:
--   DELETE FROM sections WHERE name IN ('Фильмы','Клипы','Web','Сериалы') AND domain='video';
-- (cascades to their containers/items). No-op here.
SELECT 1;
