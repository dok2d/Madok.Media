package scanner

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const headBytes = 1 << 20 // 1 MB for rename detection

// ──────────────── File processing ────────────────

func (e *Engine) processFile(ctx context.Context, fi *FileInfo, incremental bool) error {
	fi.HashHead = computeHashHead(fi.Path)

	if isAudioFile(fi.Path) {
		return e.processAudio(ctx, fi, incremental)
	} else if isVideoFile(fi.Path) {
		return e.processVideo(ctx, fi, incremental)
	}

	e.log.Debug("skipping unsupported format", "file", fi.Path)
	return nil
}

// ──────────────── Audio processing ────────────────

func (e *Engine) processAudio(ctx context.Context, fi *FileInfo, incremental bool) error {
	dbPath := filepath.ToSlash(fi.Path)

	var existingMtime time.Time
	err := e.pool.QueryRow(ctx, `SELECT mtime FROM tracks WHERE path = $1`, dbPath).Scan(&existingMtime)

	switch {
	case err == pgx.ErrNoRows:
		// New file — check for rename first
		renameID, renamed := e.detectRename(ctx, fi.HashHead)
		if renamed {
			fi.Action = ActionRenamed
			return e.handleRename(ctx, renameID, fi.Path)
		}
		return e.insertNewTrack(ctx, fi)
	case err != nil:
		return fmt.Errorf("query track %s: %w", fi.Path, err)
	default:
		if incremental && !existingMtime.IsZero() && existingMtime.Equal(fi.MTime) {
			fi.Action = ActionSkipped
			return nil
		}
		fi.Action = ActionUpdated
		return e.updateTrack(ctx, fi)
	}
}

func (e *Engine) insertNewTrack(ctx context.Context, fi *FileInfo) error {
	tags, err := ExtractAudioTags(fi.Path)
	if err != nil {
		e.log.Warn("failed to extract audio tags", "file", fi.Path, "error", err)
		fi.Action = ActionFailed
		fi.Error = err.Error()
		return e.recordFailedFile(ctx, "audio", fi.Path, err)
	}

	fi.AudioTags = tags

	var artistID, albumID *string

	// Upsert artist
	aName := sanitize(tags.Artist)
	if aName == "" {
		aName = "(Unknown Artist)"
	}
	err = e.pool.QueryRow(ctx, `
		INSERT INTO artists (name, sort_name) VALUES ($1, $2)
		ON CONFLICT DO NOTHING
		RETURNING id`, aName, strings.ToLower(aName)).Scan(&artistID)
	if err != nil && err != pgx.ErrNoRows {
		// Might have been inserted concurrently — re-query
		e.pool.QueryRow(ctx, `SELECT id FROM artists WHERE name = $1 LIMIT 1`, aName).Scan(&artistID)
	} else if err == nil {
		_ = artistID // just got the new ID
	}

	// Upsert album
	albName := sanitize(tags.Album)
	if albName == "" {
		albName = "(Unknown Album)"
	}
	err = e.pool.QueryRow(ctx, `
		INSERT INTO albums (title, artist_id) VALUES ($1, COALESCE($2, '00000000-0000-0000-0000-000000000000'::uuid))
		ON CONFLICT DO NOTHING
		RETURNING id`, albName, artistID).Scan(&albumID)
	if err != nil && err != pgx.ErrNoRows {
		e.pool.QueryRow(ctx, `SELECT id FROM albums WHERE title = $1 LIMIT 1`, albName).Scan(&albumID)
	}

	dbPath := filepath.ToSlash(fi.Path)
	bpmVal := 0
	if fi.AudioTags.BPM != nil {
		bpmVal = *fi.AudioTags.BPM
	}

	_, err = e.pool.Exec(ctx, `
		INSERT INTO tracks (path, size, mtime, hash_head, title, artist_id, album_id, track_no, disc_no, year, 
			duration_seconds, bitrate, format, bpm, replaygain_track, replaygain_album, lyrics, deleted_at)
		VALUES ($1, $2, $3, $4, $5, COALESCE($6, '00000000-0000-0000-0000-000000000000'::uuid), 
			COALESCE($7, '00000000-0000-0000-0000-000000000000'::uuid), $8, $9, $10,
			$11, $12, $13, $14, $15, $16, $17, NULL)
		ON CONFLICT (path) DO UPDATE SET
			size = EXCLUDED.size,
			mtime = EXCLUDED.mtime,
			hash_head = EXCLUDED.hash_head,
			title = EXCLUDED.title,
			track_no = EXCLUDED.track_no,
			disc_no = EXCLUDED.disc_no,
			year = EXCLUDED.year,
			duration_seconds = EXCLUDED.duration_seconds,
			bitrate = EXCLUDED.bitrate,
			format = EXCLUDED.format,
			bpm = EXCLUDED.bpm,
			replaygain_track = EXCLUDED.replaygain_track,
			replaygain_album = EXCLUDED.replaygain_album,
			lyrics = EXCLUDED.lyrics,
			deleted_at = NULL,
			updated_at = now()`,
		dbPath, fi.Size, fi.MTime, fi.HashHead, sanitize(tags.Title),
		artistID, albumID, tags.TrackNo, tags.DiscNo, tags.Year,
		tags.DurationSeconds, tags.Bitrate, tags.Format, bpmVal,
		fi.AudioTags.ReplayGainTrk, fi.AudioTags.ReplayGainAlb, tags.Lyrics,
	)

	if err != nil {
		return fmt.Errorf("insert track %s: %w", fi.Path, err)
	}

	e.log.Debug("indexed audio file", "file", fi.Path, "title", tags.Title)
	return nil
}

func (e *Engine) updateTrack(ctx context.Context, fi *FileInfo) error {
	tags, err := ExtractAudioTags(fi.Path)
	if err != nil {
		e.log.Warn("failed to re-extract audio tags", "file", fi.Path, "error", err)
		fi.Action = ActionFailed
		fi.Error = err.Error()
		return e.recordFailedFile(ctx, "audio", fi.Path, err)
	}

	fi.AudioTags = tags

	bpmVal := 0
	if fi.AudioTags.BPM != nil {
		bpmVal = *fi.AudioTags.BPM
	}

	dbPath := filepath.ToSlash(fi.Path)
	_, err = e.pool.Exec(ctx, `
		UPDATE tracks SET 
			size = $1, mtime = $2, hash_head = $3, title = $4, track_no = $5, disc_no = $6, year = $7,
			duration_seconds = $8, bitrate = $9, format = $10, bpm = $11,
			replaygain_track = $12, replaygain_album = $13, lyrics = $14, updated_at = now(), deleted_at = NULL
		WHERE path = $15`,
		fi.Size, fi.MTime, fi.HashHead, sanitize(tags.Title),
		tags.TrackNo, tags.DiscNo, tags.Year,
		tags.DurationSeconds, tags.Bitrate, tags.Format, bpmVal,
		fi.AudioTags.ReplayGainTrk, fi.AudioTags.ReplayGainAlb, tags.Lyrics,
		dbPath,
	)

	return err
}

// ──────────────── Video processing ────────────────

func (e *Engine) processVideo(ctx context.Context, fi *FileInfo, incremental bool) error {
	var existingMtime time.Time
	err := e.pool.QueryRow(ctx, `SELECT mtime FROM movies WHERE path = $1 
		UNION ALL SELECT mtime FROM episodes ep JOIN seasons s ON s.id = ep.season_id 
		JOIN series ser ON ser.id = s.series_id AND ep.path = $1 LIMIT 1`).Scan(&existingMtime)

	switch {
	case err == pgx.ErrNoRows:
		renameID, renamed := e.detectRename(ctx, fi.HashHead)
		if renamed {
			fi.Action = ActionRenamed
			return e.handleRename(ctx, renameID, fi.Path)
		}
		
		seriesInfo, isSeriesEp := ParseSeriesPath(fi.Path, e.cfg.VideoRoot)
		if isSeriesEp {
			fi.Series = seriesInfo
			return e.insertEpisode(ctx, fi)
		} else {
			return e.insertMovie(ctx, fi)
		}
	case err != nil:
		return fmt.Errorf("query video %s: %w", fi.Path, err)
	default:
		if incremental && !existingMtime.IsZero() && existingMtime.Equal(fi.MTime) {
			fi.Action = ActionSkipped
			return nil
		}
		fi.Action = ActionUpdated
		return e.updateVideo(ctx, fi)
	}
}

func (e *Engine) insertMovie(ctx context.Context, fi *FileInfo) error {
	info, err := ExtractVideoInfo(fi.Path)
	if err != nil {
		e.log.Warn("failed to extract video info", "file", fi.Path, "error", err)
		fi.Action = ActionFailed
		fi.Error = err.Error()
		return e.recordFailedFile(ctx, "video", fi.Path, err)
	}

	fi.VideoInfo = info
	title := sanitize(info.Title)
	if title == "" {
		title = filepath.Base(fi.Path)
	}

	dbPath := filepath.ToSlash(fi.Path)
	_, err = e.pool.Exec(ctx, `
		INSERT INTO movies (path, size, mtime, hash_head, title, duration_seconds, deleted_at)
		VALUES ($1, $2, $3, $4, $5, $6, NULL)
		ON CONFLICT (path) DO UPDATE SET 
			size = EXCLUDED.size, mtime = EXCLUDED.mtime, hash_head = EXCLUDED.hash_head,
			title = EXCLUDED.title, updated_at = now(), deleted_at = NULL`,
		dbPath, fi.Size, fi.MTime, fi.HashHead, title, info.Duration,
	)

	if err != nil {
		return fmt.Errorf("insert movie %s: %w", fi.Path, err)
	}

	e.log.Debug("indexed video file as movie", "file", fi.Path, "title", title)
	return nil
}

func (e *Engine) insertEpisode(ctx context.Context, fi *FileInfo) error {
	info, err := ExtractVideoInfo(fi.Path)
	if err != nil {
		e.log.Warn("failed to extract episode info", "file", fi.Path, "error", err)
		fi.Action = ActionFailed
		fi.Error = err.Error()
		return e.recordFailedFile(ctx, "video", fi.Path, err)
	}

	fi.VideoInfo = info
	epTitle := sanitize(info.Title)
	if epTitle == "" && fi.Series != nil {
		epTitle = filepath.Base(fi.Path)
	}

	si := fi.Series
	if si == nil {
		var ok bool
		si, ok = ParseSeriesPath(fi.Path, e.cfg.VideoRoot)
		if !ok {
			return fmt.Errorf("cannot parse series path for %s", fi.Path)
		}
	}

	dbPath := filepath.ToSlash(fi.Path)

	// Upsert series
	var seriesID string
	err = e.pool.QueryRow(ctx, `
		INSERT INTO series (title) VALUES ($1) ON CONFLICT DO NOTHING RETURNING id`, si.Title).Scan(&seriesID)
	if err != nil && err != pgx.ErrNoRows {
		e.pool.QueryRow(ctx, `SELECT id FROM series WHERE title = $1 LIMIT 1`, si.Title).Scan(&seriesID)
	} else if err == nil {
		_ = seriesID
	}

	// Upsert season
	var seasonID string
	err = e.pool.QueryRow(ctx, `
		INSERT INTO seasons (series_id, number) VALUES ($1, $2) 
		ON CONFLICT (series_id, number) DO NOTHING RETURNING id`, seriesID, si.SeasonNum).Scan(&seasonID)
	if err != nil && err != pgx.ErrNoRows {
		e.pool.QueryRow(ctx, `SELECT id FROM seasons WHERE series_id = $1 AND number = $2 LIMIT 1`, seriesID, si.SeasonNum).Scan(&seasonID)
	} else if err == nil {
		_ = seasonID
	}

	_, err = e.pool.Exec(ctx, `
		INSERT INTO episodes (season_id, number, path, size, mtime, hash_head, title, duration_seconds, deleted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULL)
		ON CONFLICT (path) DO UPDATE SET
			size = EXCLUDED.size, mtime = EXCLUDED.mtime, hash_head = EXCLUDED.hash_head,
			title = EXCLUDED.title, updated_at = now(), deleted_at = NULL`,
		seasonID, si.EpisodeNum, dbPath, fi.Size, fi.MTime, fi.HashHead, epTitle, info.Duration,
	)

	return err
}

func (e *Engine) updateVideo(ctx context.Context, fi *FileInfo) error {
	info, err := ExtractVideoInfo(fi.Path)
	if err != nil {
		e.log.Warn("failed to re-extract video info", "file", fi.Path, "error", err)
		fi.Action = ActionFailed
		fi.Error = err.Error()
		return e.recordFailedFile(ctx, "video", fi.Path, err)
	}

	dbPath := filepath.ToSlash(fi.Path)
	_, err = e.pool.Exec(ctx, `
		UPDATE movies SET size=$1, mtime=$2, hash_head=$3, title=$4, duration_seconds=$5, 
			updated_at=now(), deleted_at=NULL WHERE path=$6
	UNION ALL
		UPDATE episodes SET size=$1, mtime=$2, hash_head=$3, title=$4, duration_seconds=$5,
			updated_at=now(), deleted_at=NULL WHERE path=$7`,
		fi.Size, fi.MTime, fi.HashHead, sanitize(info.Title), info.Duration, dbPath, dbPath,
	)

	return err
}

// ──────────────── Rename detection ────────────────

func (e *Engine) detectRename(ctx context.Context, hashHead []byte) (uuid string, found bool) {
	var id string
	err := e.pool.QueryRow(ctx, `
		SELECT id FROM tracks WHERE hash_head = $1 AND deleted_at IS NOT NULL LIMIT 1`, hashHead).Scan(&id)
	if err == nil {
		return id, true
	}

	err = e.pool.QueryRow(ctx, `
		SELECT ep.id FROM episodes ep JOIN seasons s ON s.id = ep.season_id 
		WHERE ep.hash_head = $1 AND ep.deleted_at IS NOT NULL LIMIT 1`, hashHead).Scan(&id)
	if err == nil {
		return id, true
	}

	err = e.pool.QueryRow(ctx, `
		SELECT id FROM movies WHERE hash_head = $1 AND deleted_at IS NOT NULL LIMIT 1`).Scan(&id)
	if err == nil {
		return id, true
	}

	return "", false
}

func (e *Engine) handleRename(ctx context.Context, oldID, newPath string) error {
	dbPath := filepath.ToSlash(newPath)
	
	// Try updating track first
	result, err := e.pool.Exec(ctx, `UPDATE tracks SET path=$1, mtime=now(), deleted_at=NULL, updated_at=now() WHERE id=$2`, dbPath, oldID)
	if err != nil || result.RowsAffected() > 0 {
		return err
	}
	
	// Try episode
	_, err = e.pool.Exec(ctx, `UPDATE episodes SET path=$1, mtime=now(), deleted_at=NULL, updated_at=now() WHERE id=$2`, dbPath, oldID)
	return err
}

// ──────────────── Deleted file detection ────────────────

func (e *Engine) removeDeletedFiles(ctx context.Context, rootName string) {
	var table, col string
	switch rootName {
	case "audio":
		table, col = "tracks", "path"
	case "video":
		table, col = "movies", "path"
	default:
		return
	}

	root := ""
	switch rootName {
	case "audio":
		root = e.cfg.AudioRoot
	case "video":
		root = e.cfg.VideoRoot
	}

	rows, err := e.pool.Query(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE deleted_at IS NULL AND path LIKE $1`, col, table), root+"%")
	if err != nil {
		e.log.Error("query for stale files", "error", err)
		return
	}
	defer rows.Close()

	stalePaths := make(map[string]bool)
	for rows.Next() {
		var p string
		rows.Scan(&p)
		stalePaths[p] = true
	}

	if len(stalePaths) == 0 {
		return
	}

	for p := range stalePaths {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			_, _ = e.pool.Exec(ctx, fmt.Sprintf(`UPDATE %s SET deleted_at=now(), updated_at=now() WHERE %s=$1`, table, col), p)
			e.log.Debug("file removed from disk, marked deleted", "path", p)
		}
	}

	// Also check episodes — these have series-based paths so we handle separately
	if rootName == "audio" && e.cfg.VideoRoot != "" {
		_ = root // suppress unused warning
	}
}

// ──────────────── Failed file recording ────────────────

func (e *Engine) recordFailedFile(ctx context.Context, mediaType, path string, originalErr error) error {
	_, err := e.pool.Exec(ctx, `
		INSERT INTO failed_files (path, media_type, error, attempts) 
		VALUES ($1, $2, $3, 1)
		ON CONFLICT DO NOTHING`, filepath.ToSlash(path), mediaType, truncate(originalErr.Error(), 500))
	
	if err != nil {
		return fmt.Errorf("record failed file: %w", err)
	}
	return nil
}

// ──────────────── Hash head computation ────────────────

func computeHashHead(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	h := sha256.New()
	n, _ := io.CopyN(h, f, headBytes)
	if n == 0 {
		return nil
	}
	return h.Sum(nil)
}
