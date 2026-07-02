-- Merges are irreversible; only the index shapes are restored.
DROP INDEX IF EXISTS uq_genres_name_lower;
ALTER TABLE genres ADD CONSTRAINT genres_name_key UNIQUE (name);
DROP INDEX IF EXISTS uq_albums_artist_title_ci;
CREATE UNIQUE INDEX IF NOT EXISTS uq_albums_artist_title_ns
  ON albums (COALESCE(artist_id, '00000000-0000-0000-0000-000000000000'::uuid), title);
