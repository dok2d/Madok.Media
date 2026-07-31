DROP INDEX IF EXISTS idx_tracks_descriptors_pending;
ALTER TABLE tracks
    DROP COLUMN IF EXISTS danceability,
    DROP COLUMN IF EXISTS music_key,
    DROP COLUMN IF EXISTS music_scale,
    DROP COLUMN IF EXISTS replay_gain,
    DROP COLUMN IF EXISTS dynamic_complexity,
    DROP COLUMN IF EXISTS descriptors_analyzed_at;
