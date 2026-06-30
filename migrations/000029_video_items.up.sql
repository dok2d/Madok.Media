-- Phase A of the video redesign: a unified video model (items + generic
-- containers) owned by sections, replacing the hardcoded movies/series tables.
-- Legacy tables stay until the data migration phase; this migration only adds
-- the new shape and a section "parser" template field, plus a sanity FK fix.

-- Sections gain a parser template (how to derive structure from paths). Existing
-- display_type / auto_advance / shuffle are reused. content_type / is_builtin are
-- dropped later (phase G) once code no longer reads them.
ALTER TABLE sections ADD COLUMN IF NOT EXISTS parser TEXT NOT NULL DEFAULT 'movie';

-- Generic grouping node: a series, a season, a channel, … (0..N nesting).
CREATE TABLE IF NOT EXISTS video_container (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    section_id  UUID NOT NULL REFERENCES sections(id) ON DELETE CASCADE,
    parent_id   UUID REFERENCES video_container(id) ON DELETE CASCADE,
    level       SMALLINT NOT NULL DEFAULT 0,   -- 0 = top, 1 = child (season), …
    label       TEXT,                          -- 'series' | 'season' | 'channel'
    title       TEXT NOT NULL,
    ordinal     INTEGER NOT NULL DEFAULT 0,
    cover_id    TEXT,                           -- cover-store key (defaults to id)
    description TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- Upsert key: a title is unique within (section, parent). parent_id is nullable,
-- so coalesce to a sentinel for the unique index.
CREATE UNIQUE INDEX IF NOT EXISTS uq_video_container
    ON video_container (section_id, COALESCE(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), title);
CREATE INDEX IF NOT EXISTS idx_video_container_section ON video_container(section_id);
CREATE INDEX IF NOT EXISTS idx_video_container_parent ON video_container(parent_id);

-- A single video file (movie, episode, clip, channel video — all the same shape).
CREATE TABLE IF NOT EXISTS video_item (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    section_id       UUID NOT NULL REFERENCES sections(id) ON DELETE CASCADE,
    container_id     UUID REFERENCES video_container(id) ON DELETE SET NULL,
    path             TEXT NOT NULL UNIQUE,
    size             BIGINT,
    mtime            TIMESTAMPTZ,
    hash_head        BYTEA,
    title            TEXT NOT NULL,
    ordinal          INTEGER NOT NULL DEFAULT 0,   -- episode/track number within container
    year             INTEGER,
    duration_seconds REAL,
    description      TEXT,
    poster_path      TEXT,
    deleted_at       TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    search_tsv       tsvector GENERATED ALWAYS AS (
                         to_tsvector('russian', COALESCE(title, ''))
                         || to_tsvector('simple', COALESCE(description, ''))
                     ) STORED
);
CREATE INDEX IF NOT EXISTS idx_video_item_section   ON video_item(section_id);
CREATE INDEX IF NOT EXISTS idx_video_item_container ON video_item(container_id);
CREATE INDEX IF NOT EXISTS idx_video_item_path      ON video_item(path);
CREATE INDEX IF NOT EXISTS idx_video_item_search    ON video_item USING GIN (search_tsv);

-- Embedded audio/subtitle streams per item (replaces video_tracks).
CREATE TABLE IF NOT EXISTS video_streams (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id     UUID NOT NULL REFERENCES video_item(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('audio', 'subtitle')),
    index       INTEGER NOT NULL,
    language    TEXT,
    codec       TEXT,
    is_default  BOOLEAN NOT NULL DEFAULT false,
    UNIQUE(item_id, kind, index)
);

-- Chapters per item (replaces video_chapters for the new model).
CREATE TABLE IF NOT EXISTS video_item_chapters (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id       UUID NOT NULL REFERENCES video_item(id) ON DELETE CASCADE,
    index         INTEGER NOT NULL,
    start_seconds REAL NOT NULL,
    end_seconds   REAL,
    title         TEXT,
    UNIQUE(item_id, index)
);

-- Watched + resume position per user per item (merges watched_episodes and the
-- video part of resume_positions).
CREATE TABLE IF NOT EXISTS watched_items (
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    item_id          UUID NOT NULL REFERENCES video_item(id) ON DELETE CASCADE,
    watched_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    position_seconds REAL NOT NULL DEFAULT 0.0,
    PRIMARY KEY (user_id, item_id)
);

-- Sanity fix: listening_events referenced tracks without ON DELETE CASCADE, so
-- hard-purging a folder of audio with play history crashed on the FK. (Unrelated
-- to video, but it's the bug behind the failed move.)
ALTER TABLE listening_events DROP CONSTRAINT IF EXISTS listening_events_track_id_fkey;
ALTER TABLE listening_events ADD CONSTRAINT listening_events_track_id_fkey
    FOREIGN KEY (track_id) REFERENCES tracks(id) ON DELETE CASCADE;
