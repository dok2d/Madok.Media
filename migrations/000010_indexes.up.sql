-- ============================================================================
-- INDEXES — Stage 01: Database schema
-- All B-tree, GIN, and GiST indexes required by SPEC §9.2, §13, §19
-- ============================================================================

-- ── Tracks ────────────────────────────────────────────────────────────────
CREATE UNIQUE INDEX IF NOT EXISTS idx_tracks_path            ON tracks(path);
CREATE INDEX              IF NOT EXISTS idx_tracks_hash_head  ON tracks(hash_head);
CREATE INDEX              IF NOT EXISTS idx_tracks_mtime      ON tracks(mtime);
CREATE INDEX              IF NOT EXISTS idx_tracks_artist     ON tracks(artist_id);
CREATE INDEX              IF NOT EXISTS idx_tracks_album      ON tracks(album_id);
CREATE INDEX              IF NOT EXISTS idx_tracks_ab_trackno ON tracks(artist_id, album_id, track_no);
CREATE INDEX              IF NOT EXISTS idx_tracks_genre      ON tracks(genre_id);
CREATE INDEX              IF NOT EXISTS idx_tracks_bpm        ON tracks(bpm) WHERE bpm IS NOT NULL;
CREATE INDEX              IF NOT EXISTS idx_tracks_deleted    ON tracks(deleted_at) WHERE deleted_at IS NULL;

-- ── Artists ───────────────────────────────────────────────────────────────
CREATE INDEX IF NOT EXISTS idx_artists_sort_name   ON artists(sort_name) WHERE sort_name IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_artists_name_trgm   ON artists USING gist (name gist_trgm_ops);

-- ── Albums ────────────────────────────────────────────────────────────────
CREATE INDEX IF NOT EXISTS idx_albums_title           ON albums(title);
CREATE INDEX IF NOT EXISTS idx_albums_artist          ON albums(artist_id);
CREATE INDEX IF NOT EXISTS idx_albums_year            ON albums(year) WHERE year IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_albums_genre           ON albums(genre_id);
CREATE INDEX IF NOT EXISTS idx_albums_title_trgm      ON albums USING gist (title gist_trgm_ops);

-- ── Episodes ──────────────────────────────────────────────────────────────
CREATE UNIQUE INDEX IF NOT EXISTS idx_episodes_path         ON episodes(path);
CREATE INDEX              IF NOT EXISTS idx_episodes_season  ON episodes(season_id, number);
CREATE INDEX              IF NOT EXISTS idx_episodes_mtime   ON episodes(mtime);
CREATE INDEX              IF NOT EXISTS idx_episodes_deleted ON episodes(deleted_at) WHERE deleted_at IS NULL;

-- ── Movies ────────────────────────────────────────────────────────────────
CREATE UNIQUE INDEX IF NOT EXISTS idx_movies_path        ON movies(path);
CREATE INDEX              IF NOT EXISTS idx_movies_mtime  ON movies(mtime);
CREATE INDEX              IF NOT EXISTS idx_movies_year   ON movies(year) WHERE year IS NOT NULL;
CREATE INDEX              IF NOT EXISTS idx_movies_genre  ON movies(genre_id);
CREATE INDEX              IF NOT EXISTS idx_movies_deleted ON movies(deleted_at) WHERE deleted_at IS NULL;

-- ── Series ─────────────────────────────────────────────────────────────────
CREATE INDEX IF NOT EXISTS idx_series_title       ON series(title);
CREATE INDEX IF NOT EXISTS idx_series_title_trgm  ON series USING gist (title gist_trgm_ops);

-- ── Sessions ──────────────────────────────────────────────────────────────
CREATE INDEX IF NOT EXISTS idx_sessions_expires  ON sessions(expires_at);
CREATE INDEX IF NOT EXISTS idx_sessions_user     ON sessions(user_id);

-- ── Invites ───────────────────────────────────────────────────────────────
CREATE UNIQUE INDEX IF NOT EXISTS idx_invites_code    ON invites(code);
CREATE INDEX              IF NOT EXISTS idx_invites_expires ON invites(expires_at);

-- ── Listening events — monthly partitions already created in migration 000009.
--    Add indexes on the parent table; they propagate to all partitions automatically.
CREATE INDEX IF NOT EXISTS idx_listening_events_user_time  ON listening_events(user_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_listening_events_track      ON listening_events(track_id);
CREATE INDEX IF NOT EXISTS idx_listening_events_context    ON listening_events(context_type, context_id);

-- ── External API cache ────────────────────────────────────────────────────
CREATE INDEX IF NOT EXISTS idx_external_cache_source_query_hash   ON external_api_cache(source, query_hash);
-- Plain (immutable) index on expires_at to support cache GC sweeps.
CREATE INDEX IF NOT EXISTS idx_external_cache_expires             ON external_api_cache(expires_at);

