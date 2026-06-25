-- External API response cache: caches responses from MusicBrainz, TMDB, TVDB, etc.
CREATE TABLE IF NOT EXISTS external_api_cache (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source          TEXT NOT NULL,                    -- 'musicbrainz', 'tmdb', 'tvdb', 'discogs' etc.
    query_hash      CHAR(64) NOT NULL,                -- SHA-256 of the query parameters
    response        JSONB NOT NULL,                   -- cached HTTP response body
    fetched_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at      TIMESTAMPTZ NOT NULL              -- TTL-based expiration
);

