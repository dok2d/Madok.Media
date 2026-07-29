-- Nightride.fm — семейство synthwave/retrowave потоков (по просьбе).
INSERT INTO radio_stations (name, stream_url) VALUES
    ('Nightride (synthwave / retrowave)',        'https://stream.nightride.fm/nightride.mp3'),
    ('Chillsynth (chillsynth / chillwave)',      'https://stream.nightride.fm/chillsynth.mp3'),
    ('Datawave (synthwave / IDM)',               'https://stream.nightride.fm/datawave.mp3'),
    ('Spacesynth (spacesynth / space disco)',    'https://stream.nightride.fm/spacesynth.mp3'),
    ('Darksynth (darksynth / cyberpunk)',        'https://stream.nightride.fm/darksynth.mp3'),
    ('Horrorsynth (horrorsynth / witch house)',  'https://stream.nightride.fm/horrorsynth.mp3'),
    ('EBSM (industrial / EBM / midtempo)',       'https://stream.nightride.fm/ebsm.mp3'),
    ('Rektory (live-sets: techno, DnB)',         'https://stream.nightride.fm/rektory.mp3')
ON CONFLICT (stream_url) DO NOTHING;
