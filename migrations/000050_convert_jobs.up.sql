-- Очередь конвертации видео в целевой формат проекта (H.264+AAC MP4).
-- Одна строка = одно задание; воркер берёт queued по одному (FIFO).
CREATE TABLE IF NOT EXISTS convert_jobs (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id     UUID REFERENCES video_item(id) ON DELETE SET NULL,
    src_path    TEXT NOT NULL,
    title       TEXT NOT NULL DEFAULT '',
    opts        JSONB NOT NULL,
    status      TEXT NOT NULL DEFAULT 'queued'
                CHECK (status IN ('queued', 'running', 'done', 'error', 'cancelled')),
    progress    REAL NOT NULL DEFAULT 0,          -- 0..1
    log_tail    TEXT NOT NULL DEFAULT '',         -- хвост stderr ffmpeg
    error       TEXT,
    src_bytes   BIGINT NOT NULL DEFAULT 0,
    out_bytes   BIGINT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at  TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_convert_jobs_status ON convert_jobs(status, created_at);
