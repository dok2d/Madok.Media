-- Cached "similar artists" from an external source (Deezer related-artists,
-- keyless), matched against artists present in the local library. Refreshed
-- lazily when an artist page is opened and the cache is stale.
CREATE TABLE IF NOT EXISTS artist_similar (
    artist_id  UUID NOT NULL REFERENCES artists(id) ON DELETE CASCADE,
    similar_id UUID NOT NULL REFERENCES artists(id) ON DELETE CASCADE,
    rank       INT  NOT NULL,
    PRIMARY KEY (artist_id, similar_id)
);
ALTER TABLE artists ADD COLUMN IF NOT EXISTS similar_fetched_at TIMESTAMPTZ;
