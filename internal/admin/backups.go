package admin

import (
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
