-- Users table
CREATE TABLE IF NOT EXISTS users (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username        TEXT NOT NULL UNIQUE,
    password_hash   TEXT NOT NULL,
    role            TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin', 'user')),
    is_active       BOOLEAN NOT NULL DEFAULT true,
    lastfm_token    BYTEA,          -- encrypted token for scrobbling
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Sessions: server-side session storage
CREATE TABLE IF NOT EXISTS sessions (
    id              CHAR(64) PRIMARY KEY,  -- random token
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at      TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_agent      TEXT,
    ip              INET
);

-- Invite links (one-time use, TTL = 2 days by default)
CREATE TABLE IF NOT EXISTS invites (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code            TEXT NOT NULL UNIQUE,
    created_by      UUID NOT NULL REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at      TIMESTAMPTZ NOT NULL,
    used_by         UUID REFERENCES users(id),
    used_at         TIMESTAMPTZ
);

-- User settings profile
CREATE TABLE IF NOT EXISTS user_settings (
    user_id             UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    theme               TEXT NOT NULL DEFAULT 'system' CHECK (theme IN ('light', 'dark', 'system')),
    audio_lang_priority TEXT[] NOT NULL DEFAULT '{en}',
    equalizer_profile     JSONB,
    playback_mode       TEXT NOT NULL DEFAULT 'gapless' CHECK (playback_mode IN ('gapless', 'crossfade', 'normal')),
    crossfade_seconds   REAL NOT NULL DEFAULT 3.0,
    volume_extended     JSONB
);
