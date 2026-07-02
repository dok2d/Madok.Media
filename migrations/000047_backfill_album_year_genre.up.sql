-- Albums were created bare (title + artist): year and genre_id stayed NULL
-- forever, so the UI had no album year to show and taste-ranking by album
-- genre was blind. Backfill from the album's tracks: year = earliest track
-- year (original release), genre = the most common track genre. The scanner
-- now fills both for new albums (and refresh-meta heals stragglers).
UPDATE albums al SET year = sub.y
FROM (
    SELECT album_id, min(year) AS y FROM tracks
    WHERE deleted_at IS NULL AND year IS NOT NULL AND album_id IS NOT NULL
    GROUP BY album_id
) sub
WHERE sub.album_id = al.id AND al.year IS NULL;

UPDATE albums al SET genre_id = sub.gid
FROM (
    SELECT DISTINCT ON (album_id) album_id, genre_id AS gid
    FROM (
        SELECT album_id, genre_id, count(*) AS c FROM tracks
        WHERE deleted_at IS NULL AND genre_id IS NOT NULL AND album_id IS NOT NULL
        GROUP BY album_id, genre_id
    ) g
    ORDER BY album_id, c DESC
) sub
WHERE sub.album_id = al.id AND al.genre_id IS NULL;
