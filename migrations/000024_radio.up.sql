-- Shared internet-radio stations. Any authenticated user may add a station to
-- the shared list; only admins may delete one.
CREATE TABLE IF NOT EXISTS radio_stations (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL,
    stream_url  TEXT NOT NULL UNIQUE,
    added_by    UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Three starter stations.
INSERT INTO radio_stations (name, stream_url) VALUES
    ('DEF CON FM', 'https://ice5.somafm.com/defcon-128-mp3'),
    ('Anime FM',   'https://animefm.stream.laut.fm/animefm?t302=2024-08-10_16-18-20&uuid=18a6f936-7724-4788-b073-8cf4456c69c8'),
    ('WEFUNK Radio','https://s-17.wefunkradio.com:8443/wefunk64.mp3')
ON CONFLICT (stream_url) DO NOTHING;
