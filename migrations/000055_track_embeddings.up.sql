-- ML audio embeddings (MusiCNN via essentia-tensorflow, external analyzer):
-- a compact per-track vector capturing "how it sounds". Powers sound-based
-- similarity (seed wave, /tracks/{id}/similar) via an in-memory KNN index —
-- no pgvector required. Optional like all analyzers: absent binary → no rows,
-- everything else works as before.
CREATE TABLE track_embeddings (
    track_id   UUID PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
    model      TEXT NOT NULL,             -- e.g. 'msd-musicnn-1'
    dim        INTEGER NOT NULL,          -- vector length (200 for MusiCNN)
    embedding  REAL[] NOT NULL,           -- mean-pooled, L2-normalised
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE tracks
    ADD COLUMN ml_tags        JSONB,        -- top auto-tags {tag: prob} (MSD-50)
    ADD COLUMN ml_analyzed_at TIMESTAMPTZ;  -- when ML analysis ran (NULL = pending)

CREATE INDEX idx_tracks_ml_pending
    ON tracks (created_at)
    WHERE ml_analyzed_at IS NULL AND deleted_at IS NULL;
