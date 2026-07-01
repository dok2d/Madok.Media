-- Проверенные станции с работающими ICY-метаданными (кроме Maximum — он мету
-- не передаёт, но добавлен по просьбе как играющий поток).
INSERT INTO radio_stations (name, stream_url) VALUES
    ('WALM Classic',  'https://icecast.walmradio.com:8443/classic'),
    ('Наше радио',    'http://nashe.streamr.ru/nashe-128.mp3'),
    ('Радио Maximum', 'https://maximum.hostingradio.ru/maximum128.mp3'),
    ('RockFolk',      'https://rockfolk.ice.infomaniak.ch/rockfolk.mp3?t=1641651522250'),
    ('Klangruinen',   'https://stream.laut.fm/klangruinen')
ON CONFLICT (stream_url) DO NOTHING;
