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
	var deletedAt *time.Time
	err := e.pool.QueryRow(ctx, `SELECT mtime, deleted_at FROM tracks WHERE path = $1`, dbPath).Scan(&existingMtime, &deletedAt)

	switch {
	case err == pgx.ErrNoRows:
		// New file — hash it (rename detection + storage).
		fi.HashHead = computeHashHead(fi.Path)
		// Only a TRACK row may be a renamed copy of an audio file; the hash covers
		// just the first MiB, so a video row with the same head must not be
		// re-pointed at an audio file (the video path checks its table likewise).
		if id, table, ok := e.detectRename(ctx, fi.HashHead); ok && table == "tracks" {
			fi.Action = ActionRenamed
			return e.handleRename(ctx, table, id, fi)
		}
		fi.Action = ActionNew
		return e.insertNewTrack(ctx, fi)
	case err != nil:
		return fmt.Errorf("query track %s: %w", fi.Path, err)
	default:
		// Skip only a LIVE row whose mtime is unchanged. Compare truncated to the
		// column's microsecond precision (ext4 gives ns; pgx stores µs, so a raw
		// Equal was almost never true → incremental re-probed everything). A
		// soft-deleted row must fall through so a restored file gets revived.
		if incremental && deletedAt == nil && mtimeUnchanged(existingMtime, fi.MTime) {
			fi.Action = ActionSkipped
			return nil
		}
		fi.HashHead = computeHashHead(fi.Path)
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

	artistName, albumName, title := e.resolveAudioNames(fi, tags)
	artistIDs, primaryArtist, err := e.resolveArtists(ctx, artistName)
	if err != nil {
		return fmt.Errorf("upsert artists for %s: %w", fi.Path, err)
	}
	genreID, err := e.upsertGenre(ctx, sanitize(tags.Genre))
	if err != nil {
		return fmt.Errorf("upsert genre for %s: %w", fi.Path, err)
	}
	albumID, err := e.upsertAlbum(ctx, albumName, primaryArtist, tags.Year, genreID)
	if err != nil {
		return fmt.Errorf("upsert album for %s: %w", fi.Path, err)
	}

	dbPath := filepath.ToSlash(fi.Path)

	// If this file's folder is assigned to a music section (audiobooks, podcasts,
	// clips), tag the track with it so it stays out of the main catalog. Catalog
	// tracks keep section_id NULL.
	sectionID := e.musicSectionFor(fi.Path)

	var trackID string
	err = e.pool.QueryRow(ctx, `
		INSERT INTO tracks (path, size, mtime, hash_head, title, artist_id, album_id, track_no, disc_no, year,
			genre_id, duration_seconds, bitrate, format, bpm, replaygain_track, replaygain_album, lyrics, section_id, deleted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
			$11, $12, $13, $14, $15, $16, $17, $18, NULLIF($19,'')::uuid, NULL)
		ON CONFLICT (path) DO UPDATE SET
			size = EXCLUDED.size,
			mtime = EXCLUDED.mtime,
			hash_head = EXCLUDED.hash_head,
			title = EXCLUDED.title,
			artist_id = EXCLUDED.artist_id,
			album_id = EXCLUDED.album_id,
			track_no = EXCLUDED.track_no,
			disc_no = EXCLUDED.disc_no,
			year = EXCLUDED.year,
			genre_id = EXCLUDED.genre_id,
			duration_seconds = EXCLUDED.duration_seconds,
			bitrate = EXCLUDED.bitrate,
			format = EXCLUDED.format,
			bpm = EXCLUDED.bpm,
			replaygain_track = EXCLUDED.replaygain_track,
			replaygain_album = EXCLUDED.replaygain_album,
			lyrics = EXCLUDED.lyrics,
			section_id = EXCLUDED.section_id,
			deleted_at = NULL,
			updated_at = now()
		RETURNING id`,
		dbPath, fi.Size, fi.MTime, fi.HashHead, title,
		primaryArtist, albumID, nullInt(tags.TrackNo), nullInt(tags.DiscNo), nullInt(tags.Year),
		genreID, tags.DurationSeconds, tags.Bitrate, tags.Format, bpmValue(tags.BPM),
		tags.ReplayGainTrk, tags.ReplayGainAlb, tags.Lyrics, sectionID,
	).Scan(&trackID)
	if err != nil {
		return fmt.Errorf("insert track %s: %w", fi.Path, err)
	}

	e.setTrackArtists(ctx, trackID, artistIDs)
	if albumID != nil {
		e.addAlbumArtists(ctx, *albumID, artistIDs)
	}
	e.maybeExtractCover(ctx, fi.Path, tags, albumID)
	e.log.Debug("indexed audio file", "file", fi.Path, "title", tags.Title)
	return nil
}

// maybeExtractCover pulls embedded album art from the file into the cover store
// (once per album) and records it on the album. Best-effort; failures are logged.
func (e *Engine) maybeExtractCover(ctx context.Context, path string, tags *AudioMetadata, albumID *string) {
	if e.covers == nil || albumID == nil || tags == nil || !tags.HasCover {
		return
	}
	if e.covers.Has(*albumID, 512) {
		return // album already has a cover (this scan, a prior scan, or enrichment)
	}
	data, err := ExtractEmbeddedCover(path)
	if err != nil || len(data) == 0 {
		if err != nil {
			e.log.Debug("embedded cover extract failed", "file", path, "error", err)
		}
		return
	}
	if err := e.covers.Generate(*albumID, data); err != nil {
		e.log.Warn("embedded cover generate failed", "album", *albumID, "error", err)
		return
	}
	if _, err := e.pool.Exec(ctx,
		`UPDATE albums SET cover_path=$1, updated_at=now() WHERE id=$2 AND cover_path IS NULL`,
		*albumID, *albumID); err != nil {
		e.log.Warn("set album cover_path failed", "album", *albumID, "error", err)
	}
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

	artistName, albumName, title := e.resolveAudioNames(fi, tags)
	artistIDs, primaryArtist, err := e.resolveArtists(ctx, artistName)
	if err != nil {
		return fmt.Errorf("upsert artists for %s: %w", fi.Path, err)
	}
	genreID, err := e.upsertGenre(ctx, sanitize(tags.Genre))
	if err != nil {
		return fmt.Errorf("upsert genre for %s: %w", fi.Path, err)
	}
	albumID, err := e.upsertAlbum(ctx, albumName, primaryArtist, tags.Year, genreID)
	if err != nil {
		return fmt.Errorf("upsert album for %s: %w", fi.Path, err)
	}

	dbPath := filepath.ToSlash(fi.Path)
	sectionID := e.musicSectionFor(fi.Path)
	var trackID string
	err = e.pool.QueryRow(ctx, `
		UPDATE tracks SET
			size = $1, mtime = $2, hash_head = $3, title = $4, artist_id = $5, album_id = $6,
			track_no = $7, disc_no = $8, year = $9, genre_id = $10,
			duration_seconds = $11, bitrate = $12, format = $13,
			bpm = COALESCE($14, bpm),
			replaygain_track = $15, replaygain_album = $16, lyrics = $17,
			section_id = NULLIF($19,'')::uuid, updated_at = now(), deleted_at = NULL
		WHERE path = $18 RETURNING id`,
		fi.Size, fi.MTime, fi.HashHead, title, primaryArtist, albumID,
		nullInt(tags.TrackNo), nullInt(tags.DiscNo), nullInt(tags.Year), genreID,
		tags.DurationSeconds, tags.Bitrate, tags.Format, bpmValue(tags.BPM),
		tags.ReplayGainTrk, tags.ReplayGainAlb, tags.Lyrics,
		dbPath, sectionID,
	).Scan(&trackID)
	if err != nil {
		return fmt.Errorf("update track %s: %w", fi.Path, err)
	}
	e.setTrackArtists(ctx, trackID, artistIDs)
	if albumID != nil {
		e.addAlbumArtists(ctx, *albumID, artistIDs)
	}
	e.maybeExtractCover(ctx, fi.Path, tags, albumID)
	return nil
}

// resolveAudioNames returns artist/album/title, preferring embedded tags and
// falling back to the on-disk Artist/Album/Track layout (SPEC §4) when a tag is
// missing, so untagged libraries are still organised correctly.
func (e *Engine) resolveAudioNames(fi *FileInfo, tags *AudioMetadata) (artist, album, title string) {
	artist = sanitize(tags.Artist)
	album = sanitize(tags.Album)
	title = sanitize(tags.Title)

	if artist == "" || album == "" {
		pa, pb := ParseAudioPath(fi.Path, e.cfg.AudioRoot)
		if artist == "" {
			artist = sanitize(pa)
		}
		if album == "" {
			album = sanitize(pb)
		}
	}
	if title == "" {
		title = filenameWithoutExt(fi.Path)
	}
	return artist, album, title
}

// ──────────────── Audio lookups (upserts) ────────────────

func (e *Engine) upsertArtist(ctx context.Context, name string) (*string, error) {
	if name == "" {
		name = "(Unknown Artist)"
	}
	var id string
	err := e.pool.QueryRow(ctx, `
		INSERT INTO artists (name, sort_name) VALUES ($1, $2)
		ON CONFLICT (lower(name)) DO UPDATE SET name = EXCLUDED.name
		RETURNING id`, name, strings.ToLower(name)).Scan(&id)
	if err != nil {
		return nil, fmt.Errorf("upsert artist: %w", err)
	}
	return &id, nil
}

// upsertAlbum creates or reuses an album, filling year/genre from the track's
// tags when the album doesn't have them yet (albums used to be created bare —
// title+artist only — so year never showed anywhere in the UI).
func (e *Engine) upsertAlbum(ctx context.Context, title string, artistID *string, year int, genreID *string) (*string, error) {
	if title == "" {
		title = "(Unknown Album)"
	}
	var id string
	err := e.pool.QueryRow(ctx, `
		INSERT INTO albums (title, artist_id, year, genre_id) VALUES ($1, $2, NULLIF($3, 0), $4)
		ON CONFLICT (COALESCE(artist_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(title)) DO UPDATE SET
			title = albums.title,
			year = COALESCE(albums.year, EXCLUDED.year),
			genre_id = COALESCE(albums.genre_id, EXCLUDED.genre_id)
		RETURNING id`, title, artistID, year, genreID).Scan(&id)
	if err != nil {
		return nil, fmt.Errorf("upsert album: %w", err)
	}
	return &id, nil
}

func (e *Engine) upsertGenre(ctx context.Context, name string) (*string, error) {
	if name == "" {
		return nil, nil
	}
	var id string
	err := e.pool.QueryRow(ctx, `
		INSERT INTO genres (name) VALUES ($1)
		ON CONFLICT (lower(name)) DO UPDATE SET name = genres.name
		RETURNING id`, name).Scan(&id)
	if err != nil {
		return nil, fmt.Errorf("upsert genre: %w", err)
	}
	return &id, nil
}

// ──────────────── Video processing ────────────────

func (e *Engine) processVideo(ctx context.Context, fi *FileInfo, incremental bool) error {
	dbPath := filepath.ToSlash(fi.Path)

	// New model: a video file is indexed ONLY if its directory is assigned to a
	// section (the section's parser is the single source of truth). Unassigned
	// video is skipped — the admin adds folders into sections explicitly.
	sec := e.sectionFor(fi.Path)
	if sec == nil {
		fi.Action = ActionSkipped
		return nil
	}

	var existingMtime time.Time
	var deletedAt *time.Time
	err := e.pool.QueryRow(ctx, `SELECT mtime, deleted_at FROM video_item WHERE path=$1`, dbPath).Scan(&existingMtime, &deletedAt)
	switch {
	case err == pgx.ErrNoRows:
		fi.HashHead = computeHashHead(fi.Path)
		// A moved video file: revive the soft-deleted row (keeps watch/resume).
		if id, table, ok := e.detectRename(ctx, fi.HashHead); ok && table == "video_item" {
			fi.Action = ActionRenamed
			if rerr := e.handleRename(ctx, table, id, fi); rerr == nil {
				return e.indexVideoItem(ctx, fi, sec) // re-parse container/section at the new path
			}
		}
		fi.Action = ActionNew
		return e.indexVideoItem(ctx, fi, sec)
	case err != nil:
		return fmt.Errorf("query video_item %s: %w", fi.Path, err)
	default:
		if incremental && deletedAt == nil && mtimeUnchanged(existingMtime, fi.MTime) {
			fi.Action = ActionSkipped
			return nil
		}
		fi.HashHead = computeHashHead(fi.Path)
		fi.Action = ActionUpdated
		return e.indexVideoItem(ctx, fi, sec)
	}
}

// mtimeUnchanged compares filesystem and DB modification times at the DB
// column's microsecond precision (TIMESTAMPTZ), so nanosecond-precision ext4
// mtimes don't spuriously differ from their round-tripped stored value.
func mtimeUnchanged(dbTime, fsTime time.Time) bool {
	return !dbTime.IsZero() && dbTime.Truncate(time.Microsecond).Equal(fsTime.Truncate(time.Microsecond))
}

// lookupVideo finds an existing movie or episode by path.
func (e *Engine) lookupVideo(ctx context.Context, dbPath string) (mediaType, mediaID string, mtime time.Time, found bool, err error) {
	err = e.pool.QueryRow(ctx, `SELECT id, mtime FROM movies WHERE path = $1`, dbPath).Scan(&mediaID, &mtime)
	if err == nil {
		return "movie", mediaID, mtime, true, nil
	}
	if err != pgx.ErrNoRows {
		return "", "", time.Time{}, false, err
	}

	err = e.pool.QueryRow(ctx, `SELECT id, mtime FROM episodes WHERE path = $1`, dbPath).Scan(&mediaID, &mtime)
	if err == nil {
		return "episode", mediaID, mtime, true, nil
	}
	if err != pgx.ErrNoRows {
		return "", "", time.Time{}, false, err
	}
	return "", "", time.Time{}, false, nil
}

// underAudioRoot reports whether a path lives under the configured audio root.
func (e *Engine) underAudioRoot(path string) bool {
	root := filepath.ToSlash(e.cfg.AudioRoot)
	if root == "" {
		return false
	}
	p := filepath.ToSlash(path)
	return p == root || strings.HasPrefix(p, strings.TrimRight(root, "/")+"/")
}

// webChannel returns the channel name when a path is a "web" video, i.e. lives
// under <video_root>/youtube/<channel>/...  ("", false otherwise).
func (e *Engine) webChannel(path string) (string, bool) {
	root := filepath.ToSlash(e.cfg.VideoRoot)
	if root == "" {
		return "", false
	}
	prefix := strings.TrimRight(root, "/") + "/youtube/"
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(p, prefix)
	seg := strings.SplitN(rest, "/", 2)
	if len(seg) < 2 || seg[0] == "" {
		return "", false // file directly in youtube/ with no channel folder
	}
	return seg[0], true
}

func (e *Engine) insertMovie(ctx context.Context, fi *FileInfo, isMusicVideo bool, webChannel string) error {
	info, err := ExtractVideoInfo(fi.Path)
	if err != nil {
		e.log.Warn("failed to extract video info", "file", fi.Path, "error", err)
		fi.Action = ActionFailed
		fi.Error = err.Error()
		return e.recordFailedFile(ctx, "video", fi.Path, err)
	}

	fi.VideoInfo = info
	title := sanitize(info.Title)
	_, dirYear := MovieTitleFromPath(fi.Path, e.cfg.VideoRoot)
	year := dirYear
	if title == "" {
		// Use the file's own name (not its directory) as the title.
		title = filenameWithoutExt(fi.Path)
		if webChannel != "" {
			year = 0
		}
	}

	dbPath := filepath.ToSlash(fi.Path)
	var movieID string
	err = e.pool.QueryRow(ctx, `
		INSERT INTO movies (path, size, mtime, hash_head, title, year, duration_seconds, is_music_video, is_web, web_channel, deleted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULL)
		ON CONFLICT (path) DO UPDATE SET
			size = EXCLUDED.size, mtime = EXCLUDED.mtime, hash_head = EXCLUDED.hash_head,
			title = EXCLUDED.title, year = EXCLUDED.year, duration_seconds = EXCLUDED.duration_seconds,
			is_music_video = EXCLUDED.is_music_video, is_web = EXCLUDED.is_web, web_channel = EXCLUDED.web_channel,
			updated_at = now(), deleted_at = NULL
		RETURNING id`,
		dbPath, fi.Size, fi.MTime, fi.HashHead, title, nullInt(year), info.Duration,
		isMusicVideo, webChannel != "", nullStr(webChannel),
	).Scan(&movieID)
	if err != nil {
		return fmt.Errorf("insert movie %s: %w", fi.Path, err)
	}

	if err := e.insertVideoStreams(ctx, "movie", movieID, info); err != nil {
		return fmt.Errorf("insert movie streams %s: %w", fi.Path, err)
	}

	e.maybeGenerateVideoPoster(ctx, movieID, fi.Path, info.Duration)
	e.log.Debug("indexed video file as movie", "file", fi.Path, "title", title)
	return nil
}

// maybeGenerateVideoPoster extracts a frame at 2/3 of the runtime as the video's
// preview poster (once per item), stored in the cover store keyed by the item
// id. poster_path is stamped in BOTH catalogs: the row lives in video_item for
// the unified model or in movies for the legacy path, and updating only movies
// used to leave video_item.poster_path NULL — the cover existed on disk but
// search/channel pages saw "no poster". The stamp also runs when the cover is
// already present, so re-scans self-heal rows missed by that bug.
func (e *Engine) maybeGenerateVideoPoster(ctx context.Context, itemID, path string, duration float64) {
	if e.covers == nil || duration <= 0 {
		return
	}
	stamp := func() {
		for _, tbl := range []string{"video_item", "movies"} {
			if _, err := e.pool.Exec(ctx,
				`UPDATE `+tbl+` SET poster_path=$1, updated_at=now() WHERE id=$2 AND poster_path IS NULL`,
				itemID, itemID); err != nil {
				e.log.Warn("set poster_path failed", "table", tbl, "item", itemID, "error", err)
			}
		}
	}
	if e.covers.Has(itemID, 512) {
		stamp()
		return
	}
	data, err := ExtractVideoFrame(path, duration*2/3)
	if err != nil || len(data) == 0 {
		if err != nil {
			e.log.Debug("video poster frame failed", "file", path, "error", err)
		}
		return
	}
	if err := e.covers.Generate(itemID, data); err != nil {
		e.log.Warn("video poster generate failed", "item", itemID, "error", err)
		return
	}
	stamp()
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

	si := fi.Series
	if si == nil {
		var ok bool
		si, ok = ParseSeriesPath(fi.Path, e.cfg.VideoRoot)
		if !ok {
			return fmt.Errorf("cannot parse series path for %s", fi.Path)
		}
	}

	// Episode title comes from the embedded tag; filename is the fallback (SPEC §3).
	epTitle := sanitize(info.Title)
	if epTitle == "" {
		epTitle = filenameWithoutExt(fi.Path)
	}

	// Tag the series with the folder's section when it's a series-type section.
	sectionID := ""
	if sec := e.sectionFor(fi.Path); sec != nil && sec.contentType == "series" {
		sectionID = sec.sectionID
	}
	seriesID, err := e.upsertSeries(ctx, si.Title, sectionID)
	if err != nil {
		return fmt.Errorf("upsert series for %s: %w", fi.Path, err)
	}
	seasonID, err := e.upsertSeason(ctx, seriesID, si.SeasonNum)
	if err != nil {
		return fmt.Errorf("upsert season for %s: %w", fi.Path, err)
	}

	dbPath := filepath.ToSlash(fi.Path)
	var episodeID string
	err = e.pool.QueryRow(ctx, `
		INSERT INTO episodes (season_id, number, path, size, mtime, hash_head, title, duration_seconds, deleted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULL)
		ON CONFLICT (path) DO UPDATE SET
			season_id = EXCLUDED.season_id, number = EXCLUDED.number,
			size = EXCLUDED.size, mtime = EXCLUDED.mtime, hash_head = EXCLUDED.hash_head,
			title = EXCLUDED.title, duration_seconds = EXCLUDED.duration_seconds,
			updated_at = now(), deleted_at = NULL
		RETURNING id`,
		seasonID, si.EpisodeNum, dbPath, fi.Size, fi.MTime, fi.HashHead, epTitle, info.Duration,
	).Scan(&episodeID)
	if err != nil {
		return fmt.Errorf("insert episode %s: %w", fi.Path, err)
	}

	if err := e.insertVideoStreams(ctx, "episode", episodeID, info); err != nil {
		return fmt.Errorf("insert episode streams %s: %w", fi.Path, err)
	}
	return nil
}

func (e *Engine) updateVideo(ctx context.Context, mediaType, mediaID string, fi *FileInfo) error {
	info, err := ExtractVideoInfo(fi.Path)
	if err != nil {
		e.log.Warn("failed to re-extract video info", "file", fi.Path, "error", err)
		fi.Action = ActionFailed
		fi.Error = err.Error()
		return e.recordFailedFile(ctx, "video", fi.Path, err)
	}

	title := sanitize(info.Title)

	switch mediaType {
	case "movie":
		webCh, isWeb := e.webChannel(fi.Path)
		if title == "" {
			title = filenameWithoutExt(fi.Path) // file name, not the directory
		}
		_, err = e.pool.Exec(ctx, `
			UPDATE movies SET size=$1, mtime=$2, hash_head=$3, title=$4, duration_seconds=$5,
				is_music_video=$6, is_web=$7, web_channel=$8, updated_at=now(), deleted_at=NULL WHERE id=$9`,
			fi.Size, fi.MTime, fi.HashHead, title, info.Duration,
			e.underAudioRoot(fi.Path), isWeb, nullStr(webCh), mediaID)
		if err == nil {
			e.maybeGenerateVideoPoster(ctx, mediaID, fi.Path, info.Duration)
		}
	case "episode":
		if title == "" {
			title = filenameWithoutExt(fi.Path)
		}
		_, err = e.pool.Exec(ctx, `
			UPDATE episodes SET size=$1, mtime=$2, hash_head=$3, title=$4, duration_seconds=$5,
				updated_at=now(), deleted_at=NULL WHERE id=$6`,
			fi.Size, fi.MTime, fi.HashHead, title, info.Duration, mediaID)
	default:
		return fmt.Errorf("unknown media type %q for %s", mediaType, fi.Path)
	}
	if err != nil {
		return fmt.Errorf("update %s %s: %w", mediaType, fi.Path, err)
	}

	if err := e.insertVideoStreams(ctx, mediaType, mediaID, info); err != nil {
		return fmt.Errorf("refresh %s streams %s: %w", mediaType, fi.Path, err)
	}
	return nil
}

// upsertSeries creates/updates a series. sectionID (may be "") tags it to a
// custom series-type section so it shows under that section instead of the
// default "Сериалы".
func (e *Engine) upsertSeries(ctx context.Context, title, sectionID string) (string, error) {
	var id string
	err := e.pool.QueryRow(ctx, `
		INSERT INTO series (title, section_id) VALUES ($1, NULLIF($2,'')::uuid)
		ON CONFLICT (title) DO UPDATE SET title = EXCLUDED.title,
			section_id = COALESCE(NULLIF($2,'')::uuid, series.section_id)
		RETURNING id`, title, sectionID).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("upsert series: %w", err)
	}
	return id, nil
}

func (e *Engine) upsertSeason(ctx context.Context, seriesID string, number int) (string, error) {
	var id string
	err := e.pool.QueryRow(ctx, `
		INSERT INTO seasons (series_id, number) VALUES ($1, $2)
		ON CONFLICT (series_id, number) DO UPDATE SET number = EXCLUDED.number
		RETURNING id`, seriesID, number).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("upsert season: %w", err)
	}
	return id, nil
}

// insertVideoStreams persists audio/subtitle tracks and chapters for a movie or
// episode, replacing any previously stored streams.
func (e *Engine) insertVideoStreams(ctx context.Context, mediaType, mediaID string, info *VideoInfo) error {
	if _, err := e.pool.Exec(ctx, `DELETE FROM video_tracks WHERE media_type=$1 AND media_id=$2`, mediaType, mediaID); err != nil {
		return fmt.Errorf("clear video_tracks: %w", err)
	}
	if _, err := e.pool.Exec(ctx, `DELETE FROM video_chapters WHERE media_type=$1 AND media_id=$2`, mediaType, mediaID); err != nil {
		return fmt.Errorf("clear video_chapters: %w", err)
	}

	for _, at := range info.AudioTracks {
		_, err := e.pool.Exec(ctx, `
			INSERT INTO video_tracks (media_type, media_id, kind, index, language, codec, is_default)
			VALUES ($1, $2, 'audio', $3, $4, $5, $6)`,
			mediaType, mediaID, at.Index, nullStr(at.Language), at.Codec, at.IsDefault)
		if err != nil {
			return fmt.Errorf("insert audio track: %w", err)
		}
	}
	for _, st := range info.SubtitleTracks {
		_, err := e.pool.Exec(ctx, `
			INSERT INTO video_tracks (media_type, media_id, kind, index, language, codec, is_default)
			VALUES ($1, $2, 'subtitle', $3, $4, $5, $6)`,
			mediaType, mediaID, st.Index, nullStr(st.Language), st.Codec, st.IsDefault)
		if err != nil {
			return fmt.Errorf("insert subtitle track: %w", err)
		}
	}
	for i, ch := range info.Chapters {
		_, err := e.pool.Exec(ctx, `
			INSERT INTO video_chapters (media_type, media_id, index, start_seconds, end_seconds, title)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			mediaType, mediaID, i, ch.StartSeconds, nullFloatPos(ch.EndSeconds), nullStr(ch.Title))
		if err != nil {
			return fmt.Errorf("insert chapter: %w", err)
		}
	}
	return nil
}

// ──────────────── Rename detection ────────────────

// detectRename looks for a soft-deleted row with the same hash_head and returns
// its id and the table it belongs to ("tracks", "episodes" or "movies").
func (e *Engine) detectRename(ctx context.Context, hashHead []byte) (id, table string, found bool) {
	if len(hashHead) == 0 {
		return "", "", false
	}

	if err := e.pool.QueryRow(ctx,
		`SELECT id FROM tracks WHERE hash_head = $1 AND deleted_at IS NOT NULL LIMIT 1`, hashHead).Scan(&id); err == nil {
		return id, "tracks", true
	}
	if err := e.pool.QueryRow(ctx,
		`SELECT id FROM video_item WHERE hash_head = $1 AND deleted_at IS NOT NULL LIMIT 1`, hashHead).Scan(&id); err == nil {
		return id, "video_item", true
	}
	return "", "", false
}

// handleRename re-points a soft-deleted row at the new path, preserving the
// file's real mtime/size/hash so the next incremental scan doesn't re-probe it.
func (e *Engine) handleRename(ctx context.Context, table, oldID string, fi *FileInfo) error {
	dbPath := filepath.ToSlash(fi.Path)
	var query string
	switch table {
	case "tracks", "video_item":
		query = fmt.Sprintf(`UPDATE %s SET path=$1, size=$2, mtime=$3, hash_head=$4, deleted_at=NULL, updated_at=now() WHERE id=$5`, table)
	default:
		return fmt.Errorf("unknown rename table %q", table)
	}
	if _, err := e.pool.Exec(ctx, query, dbPath, fi.Size, fi.MTime, fi.HashHead, oldID); err != nil {
		return fmt.Errorf("apply rename in %s: %w", table, err)
	}
	e.log.Debug("detected rename, re-pointed existing entry", "table", table, "id", oldID, "new_path", fi.Path)
	return nil
}

// ──────────────── Deleted file detection ────────────────

func (e *Engine) removeDeletedFiles(ctx context.Context, rootName string) {
	switch rootName {
	case "audio":
		e.markDeletedInTable(ctx, "tracks", e.cfg.AudioRoot)
	case "video":
		// The live video catalog is video_item (migration 000031); movies/episodes
		// are the legacy tables and no longer receive new rows.
		e.markDeletedInTable(ctx, "video_item", e.cfg.VideoRoot)
	}
}

func (e *Engine) markDeletedInTable(ctx context.Context, table, root string) {
	if root == "" {
		return
	}
	rows, err := e.pool.Query(ctx,
		fmt.Sprintf(`SELECT path FROM %s WHERE deleted_at IS NULL AND path LIKE $1 ESCAPE '\'`, table),
		escapeLike(filepath.ToSlash(root))+"/%")
	if err != nil {
		e.log.Error("query for stale files", "table", table, "error", err)
		return
	}

	var stalePaths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			e.log.Error("scan stale path", "table", table, "error", err)
			continue
		}
		stalePaths = append(stalePaths, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		e.log.Error("iterate stale files", "table", table, "error", err)
		return
	}

	for _, p := range stalePaths {
		if _, err := os.Stat(filepath.FromSlash(p)); os.IsNotExist(err) {
			if _, err := e.pool.Exec(ctx,
				fmt.Sprintf(`UPDATE %s SET deleted_at=now(), updated_at=now() WHERE path=$1`, table), p); err != nil {
				e.log.Error("mark file deleted", "table", table, "path", p, "error", err)
				continue
			}
			e.log.Debug("file removed from disk, marked deleted", "table", table, "path", p)
		}
	}
}

// ──────────────── Failed file recording ────────────────

func (e *Engine) recordFailedFile(ctx context.Context, mediaType, path string, originalErr error) error {
	_, err := e.pool.Exec(ctx, `
		INSERT INTO failed_files (path, media_type, error, attempts, attempted_at)
		VALUES ($1, $2, $3, 1, now())
		ON CONFLICT (path) DO UPDATE SET
			media_type = EXCLUDED.media_type,
			error = EXCLUDED.error,
			attempts = failed_files.attempts + 1,
			attempted_at = now()`,
		filepath.ToSlash(path), mediaType, truncate(originalErr.Error(), 500))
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

// ──────────────── Null helpers ────────────────

func nullInt(v int) interface{} {
	if v == 0 {
		return nil
	}
	return v
}

func bpmValue(bpm *int) interface{} {
	if bpm == nil || *bpm == 0 {
		return nil
	}
	return *bpm
}

func nullStr(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

func nullFloatPos(f float64) interface{} {
	if f <= 0 {
		return nil
	}
	return f
}
