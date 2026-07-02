-- Case-insensitive uniqueness for genres and album titles (artists got this in
-- 000018). "Rock" vs "rock" and "Zoom" vs "ZOOM" created duplicate rows on
-- every scan because the upsert conflict targets were case-sensitive.

-- 1) Genres: merge duplicates by lower(name), keep the earliest id.
WITH canon AS (
  SELECT id, first_value(id) OVER (PARTITION BY lower(name) ORDER BY id) AS keep
  FROM genres
)
UPDATE tracks t SET genre_id = c.keep FROM canon c WHERE t.genre_id = c.id AND c.id <> c.keep;
WITH canon AS (
  SELECT id, first_value(id) OVER (PARTITION BY lower(name) ORDER BY id) AS keep
  FROM genres
)
UPDATE albums a SET genre_id = c.keep FROM canon c WHERE a.genre_id = c.id AND c.id <> c.keep;
WITH canon AS (
  SELECT id, first_value(id) OVER (PARTITION BY lower(name) ORDER BY id) AS keep
  FROM genres
)
UPDATE movies m SET genre_id = c.keep FROM canon c WHERE m.genre_id = c.id AND c.id <> c.keep;
WITH canon AS (
  SELECT id, first_value(id) OVER (PARTITION BY lower(name) ORDER BY id) AS keep
  FROM genres
)
DELETE FROM genres g USING canon c WHERE g.id = c.id AND c.id <> c.keep;

-- Replace the case-sensitive unique constraint with lower(name).
ALTER TABLE genres DROP CONSTRAINT IF EXISTS genres_name_key;
DROP INDEX IF EXISTS genres_name_key;
CREATE UNIQUE INDEX IF NOT EXISTS uq_genres_name_lower ON genres (lower(name));

-- 2) Albums: merge duplicates by (artist, lower(title)), repointing tracks and
-- carrying multi-artist credits (CASCADE would erase them on delete).
WITH canon AS (
  SELECT id, first_value(id) OVER (
    PARTITION BY COALESCE(artist_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(title)
    ORDER BY created_at, id) AS keep
  FROM albums
)
UPDATE tracks t SET album_id = c.keep FROM canon c WHERE t.album_id = c.id AND c.id <> c.keep;
WITH canon AS (
  SELECT id, first_value(id) OVER (
    PARTITION BY COALESCE(artist_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(title)
    ORDER BY created_at, id) AS keep
  FROM albums
)
INSERT INTO album_artists (album_id, artist_id, position)
SELECT c.keep, aa.artist_id, aa.position FROM album_artists aa JOIN canon c ON aa.album_id = c.id AND c.id <> c.keep
ON CONFLICT (album_id, artist_id) DO NOTHING;
WITH canon AS (
  SELECT id, first_value(id) OVER (
    PARTITION BY COALESCE(artist_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(title)
    ORDER BY created_at, id) AS keep
  FROM albums
)
DELETE FROM albums a USING canon c WHERE a.id = c.id AND c.id <> c.keep;

DROP INDEX IF EXISTS uq_albums_artist_title_ns;
CREATE UNIQUE INDEX IF NOT EXISTS uq_albums_artist_title_ci
  ON albums (COALESCE(artist_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(title));
