DELETE FROM scan_state WHERE id = 1;
ALTER TABLE scan_state DROP COLUMN IF EXISTS updated_at;
ALTER TABLE invites ALTER COLUMN expires_at DROP DEFAULT;

DROP INDEX IF EXISTS uq_failed_files_path;
DROP INDEX IF EXISTS uq_series_title;
DROP INDEX IF EXISTS uq_albums_artist_title;
DROP INDEX IF EXISTS uq_artists_name;
