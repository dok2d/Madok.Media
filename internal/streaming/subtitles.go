package streaming

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

var subtitleExts = map[string]bool{".srt": true, ".vtt": true, ".ass": true}

type subtitleEntry struct {
	ID       string `json:"id"`       // "embedded-<index>" or "ext-<filename>"
	Source   string `json:"source"`   // "embedded" | "external"
	Language string `json:"language"` // ISO code or "und"
	Codec    string `json:"codec"`
	Label    string `json:"label"`
}

func (s *Store) subtitleList(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "session required")
		return
	}
	mtype := chi.URLParam(r, "media_type")
	mid := chi.URLParam(r, "media_id")
	ctx := r.Context()

	out := []subtitleEntry{}

	// Embedded subtitle tracks recorded by the scanner.
	var rows pgx.Rows
	var err error
	if mtype == "item" {
		rows, err = s.pool.Query(ctx,
			`SELECT index, COALESCE(language,'und'), COALESCE(codec,'') FROM video_streams
			 WHERE item_id=$1 AND kind='subtitle' ORDER BY index`, mid)
	} else {
		rows, err = s.pool.Query(ctx,
			`SELECT index, COALESCE(language,'und'), COALESCE(codec,'') FROM video_tracks
			 WHERE media_type=$1 AND media_id=$2 AND kind='subtitle' ORDER BY index`, mtype, mid)
	}
	if err == nil {
		for rows.Next() {
			var idx int
			var lang, codec string
			if err := rows.Scan(&idx, &lang, &codec); err == nil {
				out = append(out, subtitleEntry{
					ID: "embedded-" + strconv.Itoa(idx), Source: "embedded",
					Language: lang, Codec: codec, Label: lang + " (embedded)",
				})
			}
		}
		rows.Close()
	}

	// External sidecar subtitle files next to the video.
	if path, err := s.videoPathByType(ctx, mtype, mid); err == nil {
		base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		dir := filepath.Dir(path)
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				name := e.Name()
				ext := strings.ToLower(filepath.Ext(name))
				if !subtitleExts[ext] || !strings.HasPrefix(name, base) {
					continue
				}
				lang := externalSubLang(name, base)
				out = append(out, subtitleEntry{
					ID: "ext-" + name, Source: "external",
					Language: lang, Codec: strings.TrimPrefix(ext, "."), Label: lang + " (external)",
				})
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"subtitles": out})
}

func externalSubLang(name, base string) string {
	mid := strings.TrimSuffix(strings.TrimPrefix(name, base), filepath.Ext(name))
	mid = strings.Trim(mid, ".")
	if mid == "" {
		return "und"
	}
	return mid
}

func (s *Store) subtitleVTT(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "session required")
		return
	}
	mtype := chi.URLParam(r, "media_type")
	mid := chi.URLParam(r, "media_id")
	track := strings.TrimSuffix(chi.URLParam(r, "track"), ".vtt")
	ctx := r.Context()

	path, err := s.videoPathByType(ctx, mtype, mid)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "video not found")
		return
	}

	var vtt []byte
	switch {
	case strings.HasPrefix(track, "embedded-"):
		idx := strings.TrimPrefix(track, "embedded-")
		// Must be a plain stream index — it becomes an ffmpeg -map argument.
		if _, cerr := strconv.Atoi(idx); cerr != nil {
			writeErr(w, http.StatusBadRequest, "bad_track", "invalid subtitle track")
			return
		}
		vtt, err = ffmpegToVTT(ctx, path, "0:"+idx)
	case strings.HasPrefix(track, "ext-"):
		extPath := filepath.Join(filepath.Dir(path), strings.TrimPrefix(track, "ext-"))
		// Compare against the directory WITH a trailing separator: a bare prefix
		// check lets "ext-../Show2/x.srt" through when a sibling dir shares the
		// prefix (/media/Show vs /media/Show2).
		if !strings.HasPrefix(filepath.Clean(extPath), filepath.Dir(path)+string(os.PathSeparator)) {
			writeErr(w, http.StatusBadRequest, "bad_path", "invalid subtitle path")
			return
		}
		if strings.EqualFold(filepath.Ext(extPath), ".vtt") {
			http.ServeFile(w, r, extPath) // already WebVTT
			return
		}
		vtt, err = ffmpegFileToVTT(ctx, extPath)
	default:
		writeErr(w, http.StatusBadRequest, "bad_track", "unknown subtitle track id")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "convert_failed", err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(vtt)
}

// ffmpegToVTT converts an embedded subtitle stream (mapSpec like "0:3") to WebVTT.
func ffmpegToVTT(ctx context.Context, srcPath, mapSpec string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", srcPath,
		"-map", mapSpec, "-c:s", "webvtt", "-f", "webvtt", "-")
	return cmd.Output()
}

// ffmpegFileToVTT converts an external .srt/.ass file to WebVTT.
func ffmpegFileToVTT(ctx context.Context, srcPath string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", srcPath, "-f", "webvtt", "-")
	return cmd.Output()
}
