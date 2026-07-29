package convert

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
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
	r.Get("/api/v1/admin/convert/fs", s.handleFS)
	r.Get("/api/v1/admin/convert/probe", s.handleProbe)
	r.Get("/api/v1/admin/convert/jobs", s.handleJobs)
	r.Post("/api/v1/admin/convert/jobs", s.handleCreateJobs)
	r.Post("/api/v1/admin/convert/mkdir", s.handleMkdir)
	r.Delete("/api/v1/admin/convert/jobs/{id}", s.handleCancelJob)
}

// handleMkdir создаёт одну вложенную папку в пределах медиатеки — для выбора
// папки назначения в конвертёре («создать новую директорию»).
func (s *Store) handleMkdir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	// Ровно одна папка: сепараторы и «..» запрещены, чтобы имя не увело за корень.
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		writeErr(w, http.StatusBadRequest, "bad_name", "недопустимое имя папки")
		return
	}
	parent, err := s.ValidatePath(req.Parent)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_path", "родительская папка вне медиатеки")
		return
	}
	if st, err := os.Stat(parent); err != nil || !st.IsDir() {
		writeErr(w, http.StatusBadRequest, "bad_path", "родительская папка не существует")
		return
	}
	full := filepath.Join(parent, name)
	if _, err := s.ValidatePath(full); err != nil { // перестраховка
		writeErr(w, http.StatusBadRequest, "bad_path", err.Error())
		return
	}
	if err := os.Mkdir(full, 0o775); err != nil && !os.IsExist(err) {
		writeErr(w, http.StatusInternalServerError, "mkdir_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": full})
}

func (s *Store) handleEncoders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{"encoders": s.AvailableEncoders()})
}

// Медиарасширения для браузера файлов: что вообще имеет смысл конвертировать.
var mediaExts = map[string]bool{
	// видео
	"mkv": true, "avi": true, "mp4": true, "m4v": true, "mov": true, "wmv": true,
	"flv": true, "webm": true, "ts": true, "mpg": true, "mpeg": true, "vob": true, "3gp": true,
	// аудио
	"mp3": true, "flac": true, "m4a": true, "aac": true, "ogg": true, "opus": true,
	"wav": true, "ape": true, "wma": true, "dts": true, "ac3": true, "tak": true,
	"wv": true, "aiff": true, "mka": true,
}

// handleFS — файловый браузер по медиа-корням: указать можно ЛЮБОЙ файл
// (в том числе не попавший в каталог как «невалидный» для плеера), но
// строго внутри корней медиатеки.
func (s *Store) handleFS(w http.ResponseWriter, r *http.Request) {
	type entry struct {
		Name  string `json:"name"`
		Path  string `json:"path"`
		Size  int64  `json:"size,omitempty"`
		Ext   string `json:"ext,omitempty"`
		Media bool   `json:"media,omitempty"`
	}
	type resp struct {
		Path   string  `json:"path"`
		Parent string  `json:"parent,omitempty"`
		Roots  []entry `json:"roots"`
		Dirs   []entry `json:"dirs"`
		Files  []entry `json:"files"`
	}
	out := resp{Roots: []entry{}, Dirs: []entry{}, Files: []entry{}}
	for _, root := range s.roots {
		out.Roots = append(out.Roots, entry{Name: filepath.Base(root), Path: root})
	}

	p := r.URL.Query().Get("path")
	if p == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	abs, err := s.ValidatePath(p)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_path", err.Error())
		return
	}
	out.Path = abs
	if parent := filepath.Dir(abs); parent != abs {
		if pv, err := s.ValidatePath(parent); err == nil {
			out.Parent = pv
		}
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read_dir", err.Error())
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(abs, name)
		if e.IsDir() {
			out.Dirs = append(out.Dirs, entry{Name: name, Path: full})
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
		out.Files = append(out.Files, entry{
			Name: name, Path: full, Size: info.Size(), Ext: ext, Media: mediaExts[ext],
		})
	}
	sort.Slice(out.Dirs, func(i, j int) bool { return out.Dirs[i].Name < out.Dirs[j].Name })
	sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].Name < out.Files[j].Name })
	writeJSON(w, http.StatusOK, out)
}

func (s *Store) handleProbe(w http.ResponseWriter, r *http.Request) {
	path, err := s.ValidatePath(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_path", err.Error())
		return
	}
	res, err := ProbeFile(r.Context(), path)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "probe_failed", err.Error())
		return
	}
	res.Streams = append([]StreamInfo{}, res.Streams...) // не отдаём nil
	writeJSON(w, http.StatusOK, res)
}

// handleCreateJobs ставит в очередь один файл или пачку с общими опциями.
func (s *Store) handleCreateJobs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
		Opts  Options  `json:"opts"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if len(req.Paths) == 0 {
		writeErr(w, http.StatusBadRequest, "no_paths", "не выбраны файлы")
		return
	}
	if req.Opts.DstDir != "" {
		dst, err := s.ValidatePath(req.Opts.DstDir)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_dst", "целевая папка вне медиатеки")
			return
		}
		if st, err := os.Stat(dst); err != nil || !st.IsDir() {
			writeErr(w, http.StatusBadRequest, "bad_dst", "целевая папка не существует")
			return
		}
		req.Opts.DstDir = dst
	}

	created, skipped := 0, []string{}
	for _, p := range req.Paths {
		abs, err := s.ValidatePath(p)
		if err != nil {
			skipped = append(skipped, filepath.Base(p)+": вне медиатеки")
			continue
		}
		if st, err := os.Stat(abs); err != nil || st.IsDir() {
			skipped = append(skipped, filepath.Base(p)+": не файл")
			continue
		}
		var busy bool
		_ = s.pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM convert_jobs
			WHERE src_path=$1 AND status IN ('queued','running'))`, abs).Scan(&busy)
		if busy {
			skipped = append(skipped, filepath.Base(p)+": уже в очереди")
			continue
		}
		var size int64
		if st, err := os.Stat(abs); err == nil {
			size = st.Size()
		}
		// item_id для связи с каталогом, если файл там есть (может и не быть).
		var itemID *string
		_ = s.pool.QueryRow(r.Context(),
			`SELECT id::text FROM video_item WHERE path=$1 AND deleted_at IS NULL`, abs).Scan(&itemID)
		optsJSON, _ := json.Marshal(req.Opts)
		if _, err := s.pool.Exec(r.Context(), `
			INSERT INTO convert_jobs (item_id, src_path, title, opts, src_bytes)
			VALUES ($1, $2, $3, $4, $5)`,
			itemID, abs, filepath.Base(abs), optsJSON, size); err != nil {
			skipped = append(skipped, filepath.Base(p)+": "+err.Error())
			continue
		}
		created++
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"created": created, "skipped": skipped})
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
