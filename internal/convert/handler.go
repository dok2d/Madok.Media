package convert

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
)

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]interface{}{"error": map[string]string{"code": code, "message": msg}})
}

// Routes — админ-эндпоинты; вызывающий оборачивает RequireAuth+RequireAdmin.
func (s *Store) Routes(r chi.Router) {
	r.Get("/api/v1/admin/convert/encoders", s.handleEncoders)
	r.Get("/api/v1/admin/convert/items", s.handleItems)
	r.Get("/api/v1/admin/convert/probe", s.handleProbe)
	r.Get("/api/v1/admin/convert/jobs", s.handleJobs)
	r.Post("/api/v1/admin/convert/jobs", s.handleCreateJob)
	r.Delete("/api/v1/admin/convert/jobs/{id}", s.handleCancelJob)
}

func (s *Store) handleEncoders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{"encoders": s.AvailableEncoders()})
}

// handleItems: видеофайлы каталога (крупные сверху) c быстрым фильтром.
// По умолчанию показываются только кандидаты на конвертацию (не .mp4) —
// уже готовые файлы прячутся за ?all=1 (пригодится для HEVC-в-mp4).
// Кодек не показываем в списке — он дорогой (ffprobe) и запрашивается
// точечно при подготовке файла.
func (s *Store) handleItems(w http.ResponseWriter, r *http.Request) {
	q := "%" + strings.ToLower(r.URL.Query().Get("q")) + "%"
	cond := "AND lower(path) NOT LIKE '%.mp4'"
	if r.URL.Query().Get("all") == "1" {
		cond = ""
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, title, path, COALESCE(size, 0), COALESCE(duration_seconds, 0)
		FROM video_item
		WHERE deleted_at IS NULL AND (lower(title) LIKE $1 OR lower(path) LIKE $1) `+cond+`
		ORDER BY size DESC NULLS LAST
		LIMIT 300`, q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	type item struct {
		ID       string  `json:"id"`
		Title    string  `json:"title"`
		Path     string  `json:"path"`
		Ext      string  `json:"ext"`
		Size     int64   `json:"size"`
		Duration float64 `json:"duration_seconds"`
	}
	out := []item{}
	for rows.Next() {
		var it item
		if rows.Scan(&it.ID, &it.Title, &it.Path, &it.Size, &it.Duration) == nil {
			it.Ext = strings.TrimPrefix(strings.ToLower(filepath.Ext(it.Path)), ".")
			out = append(out, it)
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func (s *Store) handleProbe(w http.ResponseWriter, r *http.Request) {
	itemID := r.URL.Query().Get("item")
	var path string
	if err := s.pool.QueryRow(r.Context(),
		`SELECT path FROM video_item WHERE id=$1 AND deleted_at IS NULL`, itemID).Scan(&path); err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "item not found")
		return
	}
	res, err := ProbeFile(r.Context(), path)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "probe_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Store) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ItemID string  `json:"item_id"`
		Opts   Options `json:"opts"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	var path, title string
	if err := s.pool.QueryRow(r.Context(),
		`SELECT path, title FROM video_item WHERE id=$1 AND deleted_at IS NULL`, req.ItemID).Scan(&path, &title); err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "item not found")
		return
	}
	// Один активный джоб на файл — двойная постановка почти наверняка ошибка.
	var busy bool
	_ = s.pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM convert_jobs
		WHERE src_path=$1 AND status IN ('queued','running'))`, path).Scan(&busy)
	if busy {
		writeErr(w, http.StatusConflict, "already_queued", "этот файл уже в очереди")
		return
	}
	optsJSON, _ := json.Marshal(req.Opts)
	var id string
	var size int64
	_ = s.pool.QueryRow(r.Context(), `SELECT COALESCE(size,0) FROM video_item WHERE id=$1`, req.ItemID).Scan(&size)
	if err := s.pool.QueryRow(r.Context(), `
		INSERT INTO convert_jobs (item_id, src_path, title, opts, src_bytes)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		req.ItemID, path, title, optsJSON, size).Scan(&id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}

func (s *Store) handleJobs(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, COALESCE(item_id::text,''), title, src_path, status, progress,
			COALESCE(error,''), log_tail, src_bytes, out_bytes, created_at, started_at, finished_at
		FROM convert_jobs ORDER BY created_at DESC LIMIT 50`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	type job struct {
		ID       string      `json:"id"`
		ItemID   string      `json:"item_id,omitempty"`
		Title    string      `json:"title"`
		SrcPath  string      `json:"src_path"`
		Status   string      `json:"status"`
		Progress float64     `json:"progress"`
		Error    string      `json:"error,omitempty"`
		LogTail  string      `json:"log_tail,omitempty"`
		SrcBytes int64       `json:"src_bytes"`
		OutBytes int64       `json:"out_bytes"`
		Created  interface{} `json:"created_at"`
		Started  interface{} `json:"started_at,omitempty"`
		Finished interface{} `json:"finished_at,omitempty"`
	}
	out := []job{}
	for rows.Next() {
		var j job
		if rows.Scan(&j.ID, &j.ItemID, &j.Title, &j.SrcPath, &j.Status, &j.Progress,
			&j.Error, &j.LogTail, &j.SrcBytes, &j.OutBytes, &j.Created, &j.Started, &j.Finished) == nil {
			out = append(out, j)
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func (s *Store) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	s.Cancel(r.Context(), chi.URLParam(r, "id"))
	w.WriteHeader(http.StatusNoContent)
}
