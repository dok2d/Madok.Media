-- Likes for artists and albums (favorites has always been track-only).
CREATE TABLE IF NOT EXISTS favorite_artists (
    user_id    UUID NOT NULL REFERENCES users(id)   ON DELETE CASCADE,
    artist_id  UUID NOT NULL REFERENCES artists(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, artist_id)
);

CREATE TABLE IF NOT EXISTS favorite_albums (
    user_id    UUID NOT NULL REFERENCES users(id)  ON DELETE CASCADE,
    album_id   UUID NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, album_id)
);
