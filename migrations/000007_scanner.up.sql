-- Scan state: singleton tracking current scan progress
CREATE TABLE IF NOT EXISTS scan_state (
    id                      SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1), -- singleton row
    current_root            TEXT,                           -- e.g. "/opt/media/audio" or "video"
    last_full_scan_at       TIMESTAMPTZ,
    last_incremental_scan_at TIMESTAMPTZ,
    progress_percent        REAL DEFAULT 0.0,              -- 0..100
    is_running              BOOLEAN NOT NULL DEFAULT false
);

-- Failed files: tracks that couldn't be indexed/parsed
CREATE TABLE IF NOT EXISTS failed_files (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    path            TEXT NOT NULL,                          -- absolute filesystem path
    media_type      TEXT NOT NULL CHECK (media_type IN ('audio', 'video')),
    error           TEXT NOT NULL,                          -- human-readable reason
    attempted_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    attempts        INTEGER NOT NULL DEFAULT 1
);

