-- Per-user favorite radio stations (the station list itself is shared).
CREATE TABLE IF NOT EXISTS radio_favorites (
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    station_id UUID NOT NULL REFERENCES radio_stations(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, station_id)
);
