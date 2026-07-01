DELETE FROM radio_stations WHERE stream_url IN (
    'https://icecast.walmradio.com:8443/classic',
    'http://nashe.streamr.ru/nashe-128.mp3',
    'https://maximum.hostingradio.ru/maximum128.mp3',
    'https://rockfolk.ice.infomaniak.ch/rockfolk.mp3?t=1641651522250',
    'https://stream.laut.fm/klangruinen'
);
