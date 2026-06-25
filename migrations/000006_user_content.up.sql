-- Favorites: user's liked tracks (and future: favorite videos too)
CREATE TABLE IF NOT EXISTS favorites (
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id    UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, track_id)
);

-- Dislikes: user's disliked tracks — hidden from all catalog views by default
CREATE TABLE IF NOT EXISTS dislikes (
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id    UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, track_id)
);

-- Playlists: both regular and smart playlists share this table
CREATE TABLE IF NOT EXISTS playlists (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    cover_path      TEXT,                         -- relative path to cached cover image
    position        INTEGER NOT NULL DEFAULT 0,   -- sort order in user profile
    is_smart        BOOLEAN NOT NULL DEFAULT false,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Playlist → track membership for regular playlists only
CREATE TABLE IF NOT EXISTS playlist_tracks (
    playlist_id   UUID NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
    track_id      UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    position      INTEGER NOT NULL,
    PRIMARY KEY (playlist_id, track_id),
    UNIQUE(playlist_id, position)
);

-- Smart-playlist specific rules & sorting
CREATE TABLE IF NOT EXISTS smart_playlists (
    playlist_id   UUID PRIMARY KEY REFERENCES playlists(id) ON DELETE CASCADE,
    rules         JSONB NOT NULL,                 -- rule tree (AND/OR conditions)
    sort          TEXT NOT NULL DEFAULT 'title',  -- random/recently_added/most_played/title/year/bpm
    limit_count   INTEGER                         -- null = unlimited results
);

-- Watched episode tracking per user
CREATE TABLE IF NOT EXISTS watched_episodes (
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    episode_id      UUID NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
    watched_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    position_seconds REAL NOT NULL DEFAULT 0.0,  -- where the user left off
    PRIMARY KEY (user_id, episode_id)
);

-- Resume positions: current playback state for audio sessions
CREATE TABLE IF NOT EXISTS resume_positions (
    user_id             UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    queue               JSONB,                    -- serialized list of track IDs in order
    active_index        INTEGER NOT NULL DEFAULT -1,  -- index of currently playing track (-1 = none)
    position_seconds    REAL NOT NULL DEFAULT 0.0,     -- seconds into current track
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

