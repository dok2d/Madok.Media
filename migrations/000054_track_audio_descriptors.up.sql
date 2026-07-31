-- Audio descriptors from Essentia's music extractor (streaming_extractor_music),
-- computed once per track like BPM. Feed richer «wave» radio scoring (mood by
-- danceability, harmonic-aware transitions by key) and loudness normalization.
-- All nullable: analysis is optional (the extractor binary may be absent) and
-- fills in the background, so the catalog works exactly as before without it.
ALTER TABLE tracks
    ADD COLUMN danceability        REAL,          -- Essentia danceability (~0..3, выше = танцевальнее)
    ADD COLUMN music_key           TEXT,          -- тоника: C, C#, D … (key_key)
    ADD COLUMN music_scale         TEXT,          -- лад: major | minor (key_scale)
    ADD COLUMN replay_gain         REAL,          -- дБ для нормализации громкости (replay_gain)
    ADD COLUMN dynamic_complexity  REAL,          -- динамический диапазон
    ADD COLUMN descriptors_analyzed_at TIMESTAMPTZ; -- когда экстрактор отработал (NULL = ещё нет)

-- Частичный индекс для фоновой выборки «ещё не проанализированных».
CREATE INDEX idx_tracks_descriptors_pending
    ON tracks (created_at)
    WHERE descriptors_analyzed_at IS NULL AND deleted_at IS NULL;
