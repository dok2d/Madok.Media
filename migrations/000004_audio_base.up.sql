-- Artists
CREATE TABLE IF NOT EXISTS artists (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name            TEXT NOT NULL,
    sort_name       TEXT,                     -- for alphabetical sorting
    bio             TEXT,
    external_ids    JSONB,                    -- MusicBrainz ID etc.
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Albums
CREATE TABLE IF NOT EXISTS albums (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title           TEXT NOT NULL,
    artist_id       UUID REFERENCES artists(id),   -- nullable for compilation/unknown
    year            INTEGER,
    genre_id        UUID REFERENCES genres(id),
    cover_path      TEXT,                       -- relative path to cached cover image
    external_ids    JSONB,                      -- MusicBrainz release group ID etc.
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Tracks — core audio entity
CREATE TABLE IF NOT EXISTS tracks (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    path                TEXT NOT NULL UNIQUE,     -- absolute filesystem path
    size                BIGINT,                   -- file size in bytes
    mtime               TIMESTAMPTZ,              -- last modified time (for incremental scan)
    hash_head           BYTEA,                    -- SHA-256 of first ~1 MB (rename detection)
    title               TEXT NOT NULL,
    artist_id           UUID REFERENCES artists(id),
    album_id            UUID REFERENCES albums(id),
    track_no            SMALLINT,                 -- track number within album
    disc_no             SMALLINT,                 -- disc number (multi-disc sets)
    year                INTEGER,
    genre_id            UUID REFERENCES genres(id),
    duration_seconds    REAL,                     -- total duration in seconds
    bitrate             INTEGER,                  -- average bitrate in kbps
    format              TEXT,                     -- FLAC, MP3, OGG, AAC, OPUS, WAV, etc.
    bpm                 INTEGER,                  -- beats per minute (nullable)
    replaygain_track    REAL,                     -- REPLAYGAIN_TRACK_GAIN in dB
    replaygain_album    REAL,                     -- REPLAYGAIN_ALBUM_GAIN in dB
    lyrics              TEXT,                     -- plain text lyrics (synced → v2)
    deleted_at          TIMESTAMPTZ,              -- soft delete marker
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    bpm_analyzed_at     TIMESTAMPTZ               -- when essentia BPM analysis completed
);
