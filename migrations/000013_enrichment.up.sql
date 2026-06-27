-- ============================================================================
-- Metadata enrichment support — Stage 04
-- ============================================================================

-- Marks tracks for which an external API found a confident match (SPEC §5.6).
ALTER TABLE tracks ADD COLUMN IF NOT EXISTS is_identified BOOLEAN NOT NULL DEFAULT false;

-- Albums get a description field for enrichment (artists.bio, movies/series.description already exist).
ALTER TABLE albums ADD COLUMN IF NOT EXISTS description TEXT;

CREATE INDEX IF NOT EXISTS idx_tracks_unidentified ON tracks(is_identified) WHERE is_identified = false;
