DROP INDEX IF EXISTS idx_failed_files_active;
ALTER TABLE failed_files DROP COLUMN IF EXISTS ignored;
