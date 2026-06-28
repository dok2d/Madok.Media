-- Per-video resume positions (SPEC §13, stage 13).
CREATE TABLE IF NOT EXISTS video_resume_positions (
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    media_type       TEXT NOT NULL CHECK (media_type IN ('movie', 'episode')),
    media_id         UUID NOT NULL,
    position_seconds REAL NOT NULL DEFAULT 0,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, media_type, media_id)
);
