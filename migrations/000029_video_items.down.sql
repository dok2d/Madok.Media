ALTER TABLE listening_events DROP CONSTRAINT IF EXISTS listening_events_track_id_fkey;
ALTER TABLE listening_events ADD CONSTRAINT listening_events_track_id_fkey
    FOREIGN KEY (track_id) REFERENCES tracks(id);

DROP TABLE IF EXISTS watched_items;
DROP TABLE IF EXISTS video_item_chapters;
DROP TABLE IF EXISTS video_streams;
DROP TABLE IF EXISTS video_item;
DROP TABLE IF EXISTS video_container;
ALTER TABLE sections DROP COLUMN IF EXISTS parser;
