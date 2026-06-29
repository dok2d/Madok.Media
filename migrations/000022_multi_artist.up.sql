-- Multiple artists per track / album. tracks.artist_id and albums.artist_id stay
-- as the PRIMARY artist (sort/back-compat); these join tables hold the full set.
CREATE TABLE IF NOT EXISTS track_artists (
    track_id  UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    artist_id UUID NOT NULL REFERENCES artists(id) ON DELETE CASCADE,
    position  SMALLINT NOT NULL DEFAULT 0,
    PRIMARY KEY (track_id, artist_id)
);
CREATE INDEX IF NOT EXISTS idx_track_artists_artist ON track_artists(artist_id);

CREATE TABLE IF NOT EXISTS album_artists (
    album_id  UUID NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    artist_id UUID NOT NULL REFERENCES artists(id) ON DELETE CASCADE,
    position  SMALLINT NOT NULL DEFAULT 0,
    PRIMARY KEY (album_id, artist_id)
);
CREATE INDEX IF NOT EXISTS idx_album_artists_artist ON album_artists(artist_id);

-- Admin-editable "do not split" full artist names (e.g. "Earth, Wind & Fire",
-- "AC/DC"). Stored lower-cased for case-insensitive matching.
CREATE TABLE IF NOT EXISTS artist_no_split (
    name TEXT PRIMARY KEY
);

-- Backfill the join tables from the existing single-artist links.
INSERT INTO track_artists (track_id, artist_id, position)
    SELECT id, artist_id, 0 FROM tracks WHERE artist_id IS NOT NULL
    ON CONFLICT DO NOTHING;
INSERT INTO album_artists (album_id, artist_id, position)
    SELECT id, artist_id, 0 FROM albums WHERE artist_id IS NOT NULL
    ON CONFLICT DO NOTHING;
