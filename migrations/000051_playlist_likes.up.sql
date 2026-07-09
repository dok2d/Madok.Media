-- Лайки плейлистов: треки лайкнутого плейлиста участвуют во вкусовых
-- подсчётах наравне с избранными треками (топ жанров, «Открыть новое»,
-- плейлист дня, curated-пул волны).
CREATE TABLE IF NOT EXISTS playlist_likes (
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    playlist_id UUID NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, playlist_id)
);
