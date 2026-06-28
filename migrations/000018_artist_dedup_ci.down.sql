-- The merge of duplicate artists is not reversible; only the index is restored.
DROP INDEX IF EXISTS uq_artists_name_lower;
CREATE UNIQUE INDEX IF NOT EXISTS uq_artists_name ON artists (name);
