-- Merge case-insensitive duplicate artists (e.g. created from mixed tag
-- encodings or casing) into a single canonical row, then enforce
-- case-insensitive uniqueness so future scans cannot reintroduce duplicates.

-- Repoint tracks to the canonical artist (earliest created_at wins).
WITH canon AS (
    SELECT id,
           first_value(id) OVER (PARTITION BY lower(name) ORDER BY created_at, id) AS keep_id
    FROM artists
)
UPDATE tracks t SET artist_id = c.keep_id
FROM canon c
WHERE t.artist_id = c.id AND c.id <> c.keep_id;

-- Repoint albums to the canonical artist.
WITH canon AS (
    SELECT id,
           first_value(id) OVER (PARTITION BY lower(name) ORDER BY created_at, id) AS keep_id
    FROM artists
)
UPDATE albums a SET artist_id = c.keep_id
FROM canon c
WHERE a.artist_id = c.id AND c.id <> c.keep_id;

-- Delete the now-orphaned duplicate artist rows.
WITH canon AS (
    SELECT id,
           first_value(id) OVER (PARTITION BY lower(name) ORDER BY created_at, id) AS keep_id
    FROM artists
)
DELETE FROM artists a
USING canon c
WHERE a.id = c.id AND c.id <> c.keep_id;

-- Replace the case-sensitive unique index with a case-insensitive one.
DROP INDEX IF EXISTS uq_artists_name;
CREATE UNIQUE INDEX IF NOT EXISTS uq_artists_name_lower ON artists (lower(name));
