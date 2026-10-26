package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/dok/madok-media/internal/hdr"
)

// extractVideoFrame грабит один JPEG-кадр на atSeconds, масштабируя до ≤1280px
// по ширине. Дублирует scanner.ExtractVideoFrame намеренно — catalog не
// импортирует scanner (во избежание цикла), а команда крошечная.
func extractVideoFrame(ctx context.Context, path string, atSeconds float64) ([]byte, error) {
	if atSeconds < 0 {
		atSeconds = 0
	}
	var out, stderr bytes.Buffer
	hdrArgs, toSDR := hdr.ToSDR(hdr.Detect(ctx, path))
	args := append([]string{"-v", "error"}, hdrArgs...)
	args = append(args, "-ss", strconv.FormatFloat(atSeconds, 'f', 3, 64), "-i", path,
		"-frames:v", "1", "-vf", hdr.Chain("scale='min(1280,iw)':-2", toSDR), "-f", "image2", "pipe:1")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg frame: %w [%s]", err, strings.TrimSpace(stderr.String()))
	}
	return out.Bytes(), nil
}

// itemPathDuration достаёт путь и длительность видеофайла тайтла.
func (s *Store) itemPathDuration(ctx context.Context, id string) (string, float64, error) {
	var path string
	var dur *float64
	err := s.pool.QueryRow(ctx,
		`SELECT path, duration_seconds FROM video_item WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&path, &dur)
	if err != nil {
		return "", 0, err
	}
	d := 0.0
	if dur != nil {
		d = *dur
	}
	return path, d, nil
}

// adminItemFrame отдаёт JPEG-кадр на позиции ?at=<доля 0..1> хронометража —
// живое превью для модалки выбора обложки (на диск не сохраняется).
func (s *Store) adminItemFrame(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	path, dur, err := s.itemPathDuration(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "item not found")
		return
	}
	at, _ := strconv.ParseFloat(r.URL.Query().Get("at"), 64)
	if at <= 0 || at >= 1 {
		at = 0.25
	}
	sec := at * dur
	if dur <= 0 {
		sec = 5 // длительность неизвестна — берём ранний кадр
	}
	data, err := extractVideoFrame(r.Context(), path, sec)
	if err != nil || len(data) == 0 {
		writeErr(w, http.StatusInternalServerError, "frame_failed", "не удалось извлечь кадр")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// adminSetItemCoverFrame делает обложкой тайтла кадр на позиции {at}.
func (s *Store) adminSetItemCoverFrame(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if s.covers == nil {
		writeErr(w, http.StatusServiceUnavailable, "covers_disabled", "cover storage unavailable")
		return
	}
	var req struct {
		At float64 `json:"at"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	if req.At <= 0 || req.At >= 1 {
		req.At = 0.25
	}
	path, dur, err := s.itemPathDuration(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "item not found")
		return
	}
	sec := req.At * dur
	if dur <= 0 {
		sec = 5
	}
	data, err := extractVideoFrame(r.Context(), path, sec)
	if err != nil || len(data) == 0 {
		writeErr(w, http.StatusInternalServerError, "frame_failed", "не удалось извлечь кадр")
		return
	}
	if err := s.covers.Generate(id, data); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_image", err.Error())
		return
	}
	// Ручная обложка заменяет и горизонтальный вариант (бэкдроп), иначе он
	// продолжал бы перекрывать её в 16:9-превью.
	s.covers.Remove(id + wideCoverSuffix)
	s.stampItemPoster(r.Context(), id)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// adminSetItemCover — своя обложка тайтла (multipart, поле cover): загрузка
// файлом / из буфера / перетаскиванием (frontend ImagePickModal).
func (s *Store) adminSetItemCover(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if s.covers == nil {
		writeErr(w, http.StatusServiceUnavailable, "covers_disabled", "cover storage unavailable")
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "expected multipart upload")
		return
	}
	file, _, err := r.FormFile("cover")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "missing 'cover' file")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "io_error", err.Error())
		return
	}
	if err := s.covers.Generate(id, data); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_image", err.Error())
		return
	}
	// Ручная обложка заменяет и горизонтальный вариант (бэкдроп), иначе он
	// продолжал бы перекрывать её в 16:9-превью.
	s.covers.Remove(id + wideCoverSuffix)
	s.stampItemPoster(r.Context(), id)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// stampItemPoster проставляет poster_path (=id) в обоих каталогах, чтобы
// поиск/каналы знали, что обложка есть.
func (s *Store) stampItemPoster(ctx context.Context, id string) {
	for _, tbl := range []string{"video_item", "movies"} {
		_, _ = s.pool.Exec(ctx, `UPDATE `+tbl+` SET poster_path=$1, updated_at=now() WHERE id=$1`, id)
	}
}
