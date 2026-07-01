-- Backend audit fixes: hot-path indexes, NULL-artist album dedup, enrichment
-- retry tracking, video_item rename detection.

-- Default track listing sorts by title with no usable index (full scan + sort).
CREATE INDEX IF NOT EXISTS idx_tracks_title_active ON tracks(title)
  WHERE deleted_at IS NULL;

-- Rename detection (hash_head lookup) had an index only on tracks; video lives
-- in video_item since migration 000031.
CREATE INDEX IF NOT EXISTS idx_video_item_hash_head ON video_item(hash_head);

-- Trigram index so search suggestions over video titles can use % / <-> operators.
CREATE INDEX IF NOT EXISTS idx_video_item_title_trgm ON video_item USING gist (title gist_trgm_ops);

-- ── Albums: (NULL artist, title) duplicates ────────────────────────────────
-- uq_albums_artist_title is a plain B-tree: NULLs are distinct, so every admin
-- edit with an empty artist inserted a NEW (NULL, title) album row. Merge the
-- duplicates, then enforce uniqueness with NULL folded to a sentinel uuid so
-- ON CONFLICT can target the expression.
WITH dups AS (
  SELECT id,
         first_value(id) OVER (PARTITION BY title ORDER BY created_at, id) AS keeper
  FROM albums WHERE artist_id IS NULL
)
UPDATE tracks t SET album_id = d.keeper
FROM dups d WHERE t.album_id = d.id AND d.id <> d.keeper;

DELETE FROM albums a USING (
  SELECT id,
         first_value(id) OVER (PARTITION BY title ORDER BY created_at, id) AS keeper
  FROM albums WHERE artist_id IS NULL
) d WHERE a.id = d.id AND d.id <> d.keeper;

CREATE UNIQUE INDEX IF NOT EXISTS uq_albums_artist_title_ns
  ON albums (COALESCE(artist_id, '00000000-0000-0000-0000-000000000000'::uuid), title);
DROP INDEX IF EXISTS uq_albums_artist_title;

-- ── Metadata enrichment: retry bookkeeping ─────────────────────────────────
-- Tracks unknown to MusicBrainz stayed is_identified=false forever and pinned
-- the LIMIT-50 batch; order batches by least-recently-attempted instead.
ALTER TABLE tracks ADD COLUMN IF NOT EXISTS enrich_attempted_at TIMESTAMPTZ;
ALTER TABLE movies ADD COLUMN IF NOT EXISTS enrich_attempted_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_tracks_enrich
  ON tracks(enrich_attempted_at NULLS FIRST)
  WHERE is_identified = false AND deleted_at IS NULL;
