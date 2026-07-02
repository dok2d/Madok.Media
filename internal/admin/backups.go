package admin

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// BackupInfo describes one pg_dump file produced by the backup sidecar.
type BackupInfo struct {
	Name      string    `json:"name"`
	SizeBytes int64     `json:"size_bytes"`
	ModTime   time.Time `json:"mod_time"`
}

// handleBackups lists the database dumps in the read-only backup directory,
// newest first. The directory is written by the `backup` sidecar (pg_dump -Fc)
// and mounted into the app read-only; this endpoint never creates or deletes.
func (s *Store) handleBackups(w http.ResponseWriter, r *http.Request) {
	if s.dbBackupDir == "" {
		writeJSON(w, http.StatusOK, map[string]interface{}{"data": []BackupInfo{}, "configured": false})
		return
	}
	entries, err := os.ReadDir(s.dbBackupDir)
	if err != nil {
		// Missing dir just means no backups yet — not an error to the operator.
		writeJSON(w, http.StatusOK, map[string]interface{}{"data": []BackupInfo{}, "configured": true})
		return
	}
	out := []BackupInfo{}
	for _, e := range entries {
		if e.IsDir() || !isBackupName(e.Name()) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupInfo{Name: e.Name(), SizeBytes: fi.Size(), ModTime: fi.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ModTime.After(out[j].ModTime) })
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out, "configured": true})
}

// handleBackupDownload streams one dump file. The name is validated to a bare
// dump filename (no path separators / traversal) and re-joined to the backup
// dir, so only files inside it can be served.
func (s *Store) handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	if s.dbBackupDir == "" {
		writeErr(w, http.StatusNotFound, "not_found", "backups not configured")
		return
	}
	name := chi.URLParam(r, "name")
	if !isBackupName(name) {
		writeErr(w, http.StatusBadRequest, "bad_name", "invalid backup name")
		return
	}
	path := filepath.Join(s.dbBackupDir, name)
	// Defense in depth: the resolved path must still be inside the backup dir.
	if rel, err := filepath.Rel(s.dbBackupDir, path); err != nil || strings.HasPrefix(rel, "..") {
		writeErr(w, http.StatusBadRequest, "bad_name", "invalid backup name")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "backup not found")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		writeErr(w, http.StatusNotFound, "not_found", "backup not found")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	http.ServeContent(w, r, name, fi.ModTime(), f)
}

// isBackupName accepts only a plain "<db>_<timestamp>.dump" filename — no path
// separators, no dot-dot, matching what the sidecar writes.
func isBackupName(name string) bool {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return false
	}
	return strings.HasSuffix(name, ".dump")
}

// uploadedBackupLimit bounds a single uploaded dump (the global body cap
// exempts this route, so it enforces its own).
const uploadedBackupLimit = 8 << 30 // 8 GiB

// handleBackupUpload accepts a pg_dump file (multipart field "file") and stores
// it in the backup directory under an "uploaded_" prefix — outside the sidecar's
// retention glob (<db>_*.dump), so rotation never deletes operator uploads.
// The file is written to a temp name and renamed only on full success, and is
// NEVER auto-restored: restoring stays an explicit pg_restore in the db
// container (a live app restoring its own database would be a footgun).
func (s *Store) handleBackupUpload(w http.ResponseWriter, r *http.Request) {
	if s.dbBackupDir == "" {
		writeErr(w, http.StatusNotFound, "not_found", "backups not configured")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, uploadedBackupLimit)
	// 32 MB in memory; the rest of the multipart body streams to temp files.
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_upload", "malformed upload: "+err.Error())
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_upload", "field 'file' is required")
		return
	}
	defer file.Close()

	name := sanitizeUploadName(hdr.Filename)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "bad_name", "имя файла должно оканчиваться на .dump")
		return
	}
	dst := filepath.Join(s.dbBackupDir, name)
	if _, err := os.Stat(dst); err == nil {
		writeErr(w, http.StatusConflict, "exists", "файл с таким именем уже есть")
		return
	}

	tmp, err := os.CreateTemp(s.dbBackupDir, ".upload-*")
	if err != nil {
		// Typically a read-only mount from the pre-upload compose file.
		writeErr(w, http.StatusInternalServerError, "io_error",
			"каталог бэкапов недоступен для записи (смонтируйте pg_backups без :ro): "+err.Error())
		return
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after successful rename

	if _, err := io.Copy(tmp, file); err != nil {
		tmp.Close()
		writeErr(w, http.StatusInternalServerError, "io_error", "запись прервана: "+err.Error())
		return
	}
	if err := tmp.Close(); err != nil {
		writeErr(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	if err := os.Rename(tmpName, dst); err != nil {
		writeErr(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	fi, _ := os.Stat(dst)
	var size int64
	if fi != nil {
		size = fi.Size()
	}
	s.log.Info("backup uploaded", "name", name, "size", size)
	writeJSON(w, http.StatusCreated, BackupInfo{Name: name, SizeBytes: size, ModTime: time.Now()})
}

// sanitizeUploadName reduces a client filename to a safe bare name with an
// "uploaded_" prefix and .dump suffix; returns "" when unusable.
func sanitizeUploadName(raw string) string {
	base := filepath.Base(strings.ReplaceAll(raw, `\`, "/"))
	base = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, base)
	if !strings.HasSuffix(base, ".dump") || len(base) <= len(".dump") || strings.Contains(base, "..") {
		return ""
	}
	if !strings.HasPrefix(base, "uploaded_") {
		base = "uploaded_" + base
	}
	return base
}
