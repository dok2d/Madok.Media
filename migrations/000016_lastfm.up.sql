-- Last.fm offline scrobble queue (SPEC §6, stage 14).
-- users.lastfm_token (BYTEA, encrypted session key) already exists (migration 000002).
CREATE TABLE IF NOT EXISTS lastfm_pending_scrobbles (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    artist          TEXT NOT NULL,
    track           TEXT NOT NULL,
    album           TEXT,
    duration        INTEGER,
    ts              BIGINT NOT NULL,        -- unix seconds of track start
    retries         INTEGER NOT NULL DEFAULT 0,
    failed          BOOLEAN NOT NULL DEFAULT false,
    last_attempt_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_lastfm_pending_active ON lastfm_pending_scrobbles(failed) WHERE failed = false;
