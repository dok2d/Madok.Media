package scanner

import (
	"context"
	"fmt"
	"path/filepath"
)

const noParent = "00000000-0000-0000-0000-000000000000"

// upsertContainers materialises the container chain (top→leaf) for a section and
// returns the leaf container id, or nil when there are no containers (flat/movie).
func (e *Engine) upsertContainers(ctx context.Context, sectionID string, chain []ParsedContainer) (*string, error) {
	var parent *string
	for level, c := range chain {
		parentKey := noParent
		if parent != nil {
			parentKey = *parent
		}
		var id string
		// The ON CONFLICT target must match uq_video_container's expression
		// (000056) EXACTLY — a literal sentinel, not a bound parameter, or the
		// index inference fails with 42P10. The key is source_title (the name
		// parsed from the path); the displayed title is set only on insert, so
		// a manual rename survives rescans and new episodes.
		err := e.pool.QueryRow(ctx, `
			INSERT INTO video_container (section_id, parent_id, level, label, title, source_title, ordinal)
			VALUES ($1, NULLIF($2,'`+noParent+`')::uuid, $3, $4, $5, $5, $6)
			ON CONFLICT (section_id, COALESCE(parent_id, '`+noParent+`'::uuid), source_title)
			DO UPDATE SET level = EXCLUDED.level, label = EXCLUDED.label,
			              ordinal = EXCLUDED.ordinal, updated_at = now()
			RETURNING id`,
			sectionID, parentKey, level, nullStr(c.Label), c.Title, c.Ordinal).Scan(&id)
		if err != nil {
			return nil, fmt.Errorf("upsert container %q: %w", c.Title, err)
		}
		parent = &id
	}
	return parent, nil
}

// upsertVideoItem inserts/updates one video file row and returns its id.
func (e *Engine) upsertVideoItem(ctx context.Context, sectionID string, containerID *string, fi *FileInfo,
	title string, ordinal, year int, info *VideoInfo) (string, error) {
	dbPath := filepath.ToSlash(fi.Path)
	var id string
	err := e.pool.QueryRow(ctx, `
		INSERT INTO video_item (section_id, container_id, path, size, mtime, hash_head, title, ordinal, year, duration_seconds, deleted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULL)
		ON CONFLICT (path) DO UPDATE SET
			section_id = EXCLUDED.section_id, container_id = EXCLUDED.container_id,
			size = EXCLUDED.size, mtime = EXCLUDED.mtime, hash_head = EXCLUDED.hash_head,
			title = EXCLUDED.title, ordinal = EXCLUDED.ordinal, year = EXCLUDED.year,
			duration_seconds = EXCLUDED.duration_seconds, deleted_at = NULL, updated_at = now()
		RETURNING id`,
		sectionID, containerID, dbPath, fi.Size, fi.MTime, fi.HashHead, title, ordinal, nullInt(year), info.Duration).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("upsert video_item %s: %w", fi.Path, err)
	}
	return id, nil
}

// insertItemStreams replaces the audio/subtitle streams and chapters of an item.
func (e *Engine) insertItemStreams(ctx context.Context, itemID string, info *VideoInfo) error {
	if _, err := e.pool.Exec(ctx, `DELETE FROM video_streams WHERE item_id=$1`, itemID); err != nil {
		return fmt.Errorf("clear video_streams: %w", err)
	}
	if _, err := e.pool.Exec(ctx, `DELETE FROM video_item_chapters WHERE item_id=$1`, itemID); err != nil {
		return fmt.Errorf("clear video_item_chapters: %w", err)
	}
	for _, at := range info.AudioTracks {
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO video_streams (item_id, kind, index, language, codec, is_default)
			VALUES ($1, 'audio', $2, $3, $4, $5)`,
			itemID, at.Index, nullStr(at.Language), at.Codec, at.IsDefault); err != nil {
			return fmt.Errorf("insert audio stream: %w", err)
		}
	}
	for _, st := range info.SubtitleTracks {
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO video_streams (item_id, kind, index, language, codec, is_default)
			VALUES ($1, 'subtitle', $2, $3, $4, $5)`,
			itemID, st.Index, nullStr(st.Language), st.Codec, st.IsDefault); err != nil {
			return fmt.Errorf("insert subtitle stream: %w", err)
		}
	}
	for i, ch := range info.Chapters {
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO video_item_chapters (item_id, index, start_seconds, end_seconds, title)
			VALUES ($1, $2, $3, $4, $5)`,
			itemID, i, ch.StartSeconds, nullFloatPos(ch.EndSeconds), nullStr(ch.Title)); err != nil {
			return fmt.Errorf("insert item chapter: %w", err)
		}
	}
	return nil
}

// indexVideoItem is the new-model video pipeline: resolve the section's parser,
// derive containers/title/ordinal from the path, extract ffprobe metadata, and
// upsert the container chain + item + streams. Used by processVideo.
func (e *Engine) indexVideoItem(ctx context.Context, fi *FileInfo, sec *sectionDir) error {
	info, err := ExtractVideoInfo(fi.Path)
	if err != nil {
		e.log.Warn("failed to extract video info", "file", fi.Path, "error", err)
		fi.Action = ActionFailed
		fi.Error = err.Error()
		return e.recordFailedFile(ctx, "video", fi.Path, err)
	}
	fi.VideoInfo = info

	pv := ParseVideo(sec.parser, fi.Path, sec.path)
	title := sanitize(info.Title)
	if title == "" {
		title = pv.Title
	}
	if title == "" {
		title = filenameWithoutExt(fi.Path)
	}

	containerID, err := e.upsertContainers(ctx, sec.sectionID, pv.Containers)
	if err != nil {
		return err
	}
	itemID, err := e.upsertVideoItem(ctx, sec.sectionID, containerID, fi, title, pv.Ordinal, pv.Year, info)
	if err != nil {
		return err
	}
	if err := e.insertItemStreams(ctx, itemID, info); err != nil {
		return fmt.Errorf("insert item streams %s: %w", fi.Path, err)
	}
	e.maybeGenerateVideoPoster(ctx, itemID, fi.Path, info.Duration)
	e.log.Debug("indexed video item", "file", fi.Path, "title", title, "section", sec.sectionID)
	return nil
}
