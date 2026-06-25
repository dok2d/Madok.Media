-- Movies — standalone films
CREATE TABLE IF NOT EXISTS movies (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    path            TEXT NOT NULL UNIQUE,         -- absolute filesystem path
    size            BIGINT,                       -- file size in bytes
    mtime           TIMESTAMPTZ,                  -- last modified time
    hash_head       BYTEA,                        -- SHA-256 of first ~1 MB
    title           TEXT NOT NULL,
    year            INTEGER,
    genre_id        UUID REFERENCES genres(id),
    duration_seconds REAL,
    description     TEXT,                         -- from TMDB or embedded metadata
    poster_path     TEXT,                         -- relative path to cached poster
    external_ids    JSONB,                        -- TMDB movie ID etc.
    deleted_at      TIMESTAMPTZ,                  -- soft delete marker
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Series — TV shows / anime series
CREATE TABLE IF NOT EXISTS series (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title           TEXT NOT NULL,                -- unique within the catalog context
    description     TEXT,                         -- from TMDB/TVDB
    poster_path     TEXT,                         -- relative path to cached poster
    external_ids    JSONB,                        -- TMDB series ID, TVDB ID
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Seasons for a series
CREATE TABLE IF NOT EXISTS seasons (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    series_id       UUID NOT NULL REFERENCES series(id) ON DELETE CASCADE,
    number          SMALLINT NOT NULL,            -- season number
    description     TEXT,
    poster_path     TEXT,
    UNIQUE(series_id, number)
);

-- Episodes — individual episodes of a series
CREATE TABLE IF NOT EXISTS episodes (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    season_id           UUID NOT NULL REFERENCES seasons(id) ON DELETE CASCADE,
    number              SMALLINT NOT NULL,        -- episode number within season
    path                TEXT NOT NULL UNIQUE,     -- absolute filesystem path
    size                BIGINT,
    mtime               TIMESTAMPTZ,
    hash_head           BYTEA,                    -- SHA-256 of first ~1 MB
    title               TEXT NOT NULL,            -- from embedded tag "title" or filename fallback
    duration_seconds    REAL,
    description         TEXT,
    thumbnail_path      TEXT,                     -- relative path to generated sprite-sheet cover
    deleted_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Video tracks: audio and subtitle tracks for movies and episodes
CREATE TABLE IF NOT EXISTS video_tracks (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    media_type      TEXT NOT NULL CHECK (media_type IN ('movie', 'episode')),
    media_id        UUID NOT NULL,                -- FK to movies.id or episodes.id
    kind            TEXT NOT NULL CHECK (kind IN ('audio', 'subtitle')),
    index           INTEGER NOT NULL,             -- stream index in the container
    language        TEXT,                         -- ISO 639-2/B language code
    codec           TEXT,                         -- aac, opus, mp3, ac3, dts, vtt, srt, ass etc.
    is_default      BOOLEAN NOT NULL DEFAULT false,
    UNIQUE(media_type, media_id, kind, index)
);

-- Video chapters — timestamps for next/previous chapter buttons only
CREATE TABLE IF NOT EXISTS video_chapters (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    media_type          TEXT NOT NULL CHECK (media_type IN ('movie', 'episode')),
    media_id            UUID NOT NULL,            -- FK to movies.id or episodes.id
    index               INTEGER NOT NULL,         -- chapter number
    start_seconds       REAL NOT NULL,
    end_seconds         REAL,                     -- null = until end of media
    title               TEXT,                     -- stored but not displayed in UI
    UNIQUE(media_type, media_id, index)
);
