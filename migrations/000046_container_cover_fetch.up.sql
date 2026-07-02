-- Attempt stamp for external container-cover fetches (TVMaze): containers the
-- source doesn't know rotate out of the batch and get retried after a window.
ALTER TABLE video_container ADD COLUMN IF NOT EXISTS cover_fetched_at TIMESTAMPTZ;
