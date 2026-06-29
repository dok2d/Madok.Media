-- Cache of the per-user "Playlist of the day". Regenerated when day_key changes
-- (the day boundary is 06:00 server time) so each day yields a fresh selection,
-- while requests within the same day return the stored, stable set.
CREATE TABLE IF NOT EXISTS playlist_of_day (
    user_id      UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    day_key      DATE NOT NULL,
    likes_count  INTEGER NOT NULL DEFAULT 0,  -- favourites snapshot; change forces regen
    track_ids    UUID[] NOT NULL DEFAULT '{}',
    generated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
