-- Admin can ignore (handle) failed files so they drop out of the active list (stage 15).
ALTER TABLE failed_files ADD COLUMN IF NOT EXISTS ignored BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS idx_failed_files_active ON failed_files(ignored) WHERE ignored = false;
