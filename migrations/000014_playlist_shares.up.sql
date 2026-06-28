-- Playlist sharing between registered users (SPEC §14.1, stage 11).
CREATE TABLE IF NOT EXISTS playlist_shares (
    playlist_id         UUID NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
    shared_with_user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (playlist_id, shared_with_user_id)
);

CREATE INDEX IF NOT EXISTS idx_playlist_shares_user ON playlist_shares(shared_with_user_id);
