-- Listening events: detailed playback history for analytics and future recommender (v2)
-- Partitioned monthly on started_at for performance control.
CREATE TABLE IF NOT EXISTS listening_events (
    id              UUID DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES users(id),
    track_id        UUID NOT NULL REFERENCES tracks(id),
    started_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    played_seconds  REAL NOT NULL DEFAULT 0.0,
    completed       BOOLEAN NOT NULL DEFAULT false,
    context_type    TEXT CHECK (context_type IN ('playlist', 'album', 'artist', 'shuffle', 'search', 'smart', 'recommend')),
    context_id      UUID,
    PRIMARY KEY (id, started_at)
) PARTITION BY RANGE (started_at);

-- Pre-created monthly partitions from 2025 through 2030.
-- For ongoing maintenance, add new partitions before they are needed.
CREATE TABLE IF NOT EXISTS listening_events_2025_01 PARTITION OF listening_events FOR VALUES FROM ('2025-01-01') TO ('2025-02-01');
CREATE TABLE IF NOT EXISTS listening_events_2025_02 PARTITION OF listening_events FOR VALUES FROM ('2025-02-01') TO ('2025-03-01');
CREATE TABLE IF NOT EXISTS listening_events_2025_03 PARTITION OF listening_events FOR VALUES FROM ('2025-03-01') TO ('2025-04-01');
CREATE TABLE IF NOT EXISTS listening_events_2025_04 PARTITION OF listening_events FOR VALUES FROM ('2025-04-01') TO ('2025-05-01');
CREATE TABLE IF NOT EXISTS listening_events_2025_05 PARTITION OF listening_events FOR VALUES FROM ('2025-05-01') TO ('2025-06-01');
CREATE TABLE IF NOT EXISTS listening_events_2025_06 PARTITION OF listening_events FOR VALUES FROM ('2025-06-01') TO ('2025-07-01');
CREATE TABLE IF NOT EXISTS listening_events_2025_07 PARTITION OF listening_events FOR VALUES FROM ('2025-07-01') TO ('2025-08-01');
CREATE TABLE IF NOT EXISTS listening_events_2025_08 PARTITION OF listening_events FOR VALUES FROM ('2025-08-01') TO ('2025-09-01');
CREATE TABLE IF NOT EXISTS listening_events_2025_09 PARTITION OF listening_events FOR VALUES FROM ('2025-09-01') TO ('2025-10-01');
CREATE TABLE IF NOT EXISTS listening_events_2025_10 PARTITION OF listening_events FOR VALUES FROM ('2025-10-01') TO ('2025-11-01');
CREATE TABLE IF NOT EXISTS listening_events_2025_11 PARTITION OF listening_events FOR VALUES FROM ('2025-11-01') TO ('2025-12-01');
CREATE TABLE IF NOT EXISTS listening_events_2025_12 PARTITION OF listening_events FOR VALUES FROM ('2025-12-01') TO ('2026-01-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_01 PARTITION OF listening_events FOR VALUES FROM ('2026-01-01') TO ('2026-02-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_02 PARTITION OF listening_events FOR VALUES FROM ('2026-02-01') TO ('2026-03-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_03 PARTITION OF listening_events FOR VALUES FROM ('2026-03-01') TO ('2026-04-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_04 PARTITION OF listening_events FOR VALUES FROM ('2026-04-01') TO ('2026-05-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_05 PARTITION OF listening_events FOR VALUES FROM ('2026-05-01') TO ('2026-06-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_06 PARTITION OF listening_events FOR VALUES FROM ('2026-06-01') TO ('2026-07-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_07 PARTITION OF listening_events FOR VALUES FROM ('2026-07-01') TO ('2026-08-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_08 PARTITION OF listening_events FOR VALUES FROM ('2026-08-01') TO ('2026-09-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_09 PARTITION OF listening_events FOR VALUES FROM ('2026-09-01') TO ('2026-10-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_10 PARTITION OF listening_events FOR VALUES FROM ('2026-10-01') TO ('2026-11-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_11 PARTITION OF listening_events FOR VALUES FROM ('2026-11-01') TO ('2026-12-01');
CREATE TABLE IF NOT EXISTS listening_events_2026_12 PARTITION OF listening_events FOR VALUES FROM ('2026-12-01') TO ('2027-01-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_01 PARTITION OF listening_events FOR VALUES FROM ('2027-01-01') TO ('2027-02-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_02 PARTITION OF listening_events FOR VALUES FROM ('2027-02-01') TO ('2027-03-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_03 PARTITION OF listening_events FOR VALUES FROM ('2027-03-01') TO ('2027-04-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_04 PARTITION OF listening_events FOR VALUES FROM ('2027-04-01') TO ('2027-05-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_05 PARTITION OF listening_events FOR VALUES FROM ('2027-05-01') TO ('2027-06-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_06 PARTITION OF listening_events FOR VALUES FROM ('2027-06-01') TO ('2027-07-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_07 PARTITION OF listening_events FOR VALUES FROM ('2027-07-01') TO ('2027-08-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_08 PARTITION OF listening_events FOR VALUES FROM ('2027-08-01') TO ('2027-09-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_09 PARTITION OF listening_events FOR VALUES FROM ('2027-09-01') TO ('2027-10-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_10 PARTITION OF listening_events FOR VALUES FROM ('2027-10-01') TO ('2027-11-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_11 PARTITION OF listening_events FOR VALUES FROM ('2027-11-01') TO ('2027-12-01');
CREATE TABLE IF NOT EXISTS listening_events_2027_12 PARTITION OF listening_events FOR VALUES FROM ('2027-12-01') TO ('2028-01-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_01 PARTITION OF listening_events FOR VALUES FROM ('2028-01-01') TO ('2028-02-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_02 PARTITION OF listening_events FOR VALUES FROM ('2028-02-01') TO ('2028-03-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_03 PARTITION OF listening_events FOR VALUES FROM ('2028-03-01') TO ('2028-04-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_04 PARTITION OF listening_events FOR VALUES FROM ('2028-04-01') TO ('2028-05-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_05 PARTITION OF listening_events FOR VALUES FROM ('2028-05-01') TO ('2028-06-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_06 PARTITION OF listening_events FOR VALUES FROM ('2028-06-01') TO ('2028-07-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_07 PARTITION OF listening_events FOR VALUES FROM ('2028-07-01') TO ('2028-08-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_08 PARTITION OF listening_events FOR VALUES FROM ('2028-08-01') TO ('2028-09-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_09 PARTITION OF listening_events FOR VALUES FROM ('2028-09-01') TO ('2028-10-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_10 PARTITION OF listening_events FOR VALUES FROM ('2028-10-01') TO ('2028-11-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_11 PARTITION OF listening_events FOR VALUES FROM ('2028-11-01') TO ('2028-12-01');
CREATE TABLE IF NOT EXISTS listening_events_2028_12 PARTITION OF listening_events FOR VALUES FROM ('2028-12-01') TO ('2029-01-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_01 PARTITION OF listening_events FOR VALUES FROM ('2029-01-01') TO ('2029-02-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_02 PARTITION OF listening_events FOR VALUES FROM ('2029-02-01') TO ('2029-03-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_03 PARTITION OF listening_events FOR VALUES FROM ('2029-03-01') TO ('2029-04-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_04 PARTITION OF listening_events FOR VALUES FROM ('2029-04-01') TO ('2029-05-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_05 PARTITION OF listening_events FOR VALUES FROM ('2029-05-01') TO ('2029-06-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_06 PARTITION OF listening_events FOR VALUES FROM ('2029-06-01') TO ('2029-07-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_07 PARTITION OF listening_events FOR VALUES FROM ('2029-07-01') TO ('2029-08-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_08 PARTITION OF listening_events FOR VALUES FROM ('2029-08-01') TO ('2029-09-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_09 PARTITION OF listening_events FOR VALUES FROM ('2029-09-01') TO ('2029-10-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_10 PARTITION OF listening_events FOR VALUES FROM ('2029-10-01') TO ('2029-11-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_11 PARTITION OF listening_events FOR VALUES FROM ('2029-11-01') TO ('2029-12-01');
CREATE TABLE IF NOT EXISTS listening_events_2029_12 PARTITION OF listening_events FOR VALUES FROM ('2029-12-01') TO ('2030-01-01');

-- Catch-all partition so inserts past the pre-created range never fail.
-- Replace with dedicated monthly partitions over time (see docs/db-maintenance.md).
CREATE TABLE IF NOT EXISTS listening_events_default PARTITION OF listening_events DEFAULT;
