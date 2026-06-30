// Package download serves catalog media as file/zip attachments.
package download

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
)

// File is one entry in a zip download.
type File struct {
	Path string // absolute filesystem path
	Name string // entry name inside the archive (defaults to base of Path)
}

func disposition(name string) string {
	// RFC 5987 encoding so non-ASCII (Cyrillic) filenames survive.
	return "attachment; filename*=UTF-8''" + url.PathEscape(name)
}

// ServeFile sends a single file as an attachment (with Range support).
func ServeFile(w http.ResponseWriter, r *http.Request, path string) {
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, `{"error":{"code":"not_found","message":"file missing on disk"}}`, http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	name := filepath.Base(path)
	w.Header().Set("Content-Disposition", disposition(name))
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// ServeZip streams the given files as a single zip attachment named zipName.
// Missing files are skipped; duplicate entry names are disambiguated.
func ServeZip(w http.ResponseWriter, r *http.Request, zipName string, files []File) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", disposition(zipName))

	zw := zip.NewWriter(w)
	defer zw.Close()

	used := map[string]int{}
	for _, fl := range files {
		f, err := os.Open(fl.Path)
		if err != nil {
			continue // skip files missing on disk
		}
		name := fl.Name
		if name == "" {
			name = filepath.Base(fl.Path)
		}
		base := name
		if n := used[base]; n > 0 {
			ext := filepath.Ext(name)
			name = fmt.Sprintf("%s (%d)%s", name[:len(name)-len(ext)], n, ext)
		}
		used[base]++
		entry, err := zw.Create(name)
		if err != nil {
			f.Close()
			return
		}
		_, _ = io.Copy(entry, f)
		f.Close()
	}
}
