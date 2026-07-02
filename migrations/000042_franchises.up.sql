-- Manual movie franchises: an admin groups related movies so they appear as
-- one card in the Movies grid instead of scattering through the list.
CREATE TABLE IF NOT EXISTS franchises (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title      TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_franchises_title_lower ON franchises (lower(title));

ALTER TABLE movies ADD COLUMN IF NOT EXISTS franchise_id UUID REFERENCES franchises(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_movies_franchise ON movies (franchise_id) WHERE franchise_id IS NOT NULL;
