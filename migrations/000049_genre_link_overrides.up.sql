-- Admin point-tuning of the genre map: manually added links and hidden
-- auto-derived (shared-artist) links. The pair is canonical: genre_a < genre_b.
CREATE TABLE IF NOT EXISTS genre_link_overrides (
    genre_a     UUID NOT NULL REFERENCES genres(id) ON DELETE CASCADE,
    genre_b     UUID NOT NULL REFERENCES genres(id) ON DELETE CASCADE,
    mode        TEXT NOT NULL CHECK (mode IN ('add', 'hide')),
    weight      REAL NOT NULL DEFAULT 0.5 CHECK (weight > 0 AND weight <= 1),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (genre_a, genre_b),
    CHECK (genre_a < genre_b)
);
