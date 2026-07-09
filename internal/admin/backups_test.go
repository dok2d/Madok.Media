package admin

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

// Архив ручного бэкапа содержит database.dump и все обложки под covers/.
func TestWriteBackupArchive(t *testing.T) {
	dir := t.TempDir()
	coversDir := filepath.Join(dir, "covers")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Обложки + скрытый файл (должен игнорироваться).
	for _, n := range []string{"a_512f.jpg", "b_128f.jpg"} {
		if err := os.WriteFile(filepath.Join(coversDir, n), []byte("JPEGDATA-"+n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(coversDir, ".hidden"), []byte("x"), 0o644)

	dump := filepath.Join(dir, "db.part")
	if err := os.WriteFile(dump, []byte("PGDUMPCONTENT"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := &Store{coversDir: coversDir}
	if !s.hasCovers() {
		t.Fatal("hasCovers должен быть true")
	}
	arc := filepath.Join(dir, "backup.tar.gz")
	if err := s.writeBackupArchive(arc, dump); err != nil {
		t.Fatalf("writeBackupArchive: %v", err)
	}

	f, err := os.Open(arc)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	found := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		buf := make([]byte, hdr.Size)
		_, _ = tr.Read(buf)
		found[hdr.Name] = string(buf)
	}
	if found["database.dump"] != "PGDUMPCONTENT" {
		t.Errorf("database.dump отсутствует/повреждён: %q", found["database.dump"])
	}
	if found["covers/a_512f.jpg"] != "JPEGDATA-a_512f.jpg" {
		t.Errorf("обложка a не в архиве: %q", found["covers/a_512f.jpg"])
	}
	if _, ok := found["covers/b_128f.jpg"]; !ok {
		t.Errorf("обложка b не в архиве")
	}
	if _, ok := found["covers/.hidden"]; ok {
		t.Errorf("скрытый файл не должен попадать в архив")
	}
}

func TestHasCoversEmpty(t *testing.T) {
	if (&Store{coversDir: ""}).hasCovers() {
		t.Error("пустой coversDir → hasCovers false")
	}
	dir := t.TempDir()
	if (&Store{coversDir: dir}).hasCovers() {
		t.Error("пустая папка → hasCovers false")
	}
}

// .tar.gz — валидное имя бэкапа (list/download/upload).
func TestIsBackupNameArchive(t *testing.T) {
	for _, ok := range []string{"catalog_20260101.dump", "manual_20260101T000000Z.tar.gz"} {
		if !isBackupName(ok) {
			t.Errorf("%q должно быть валидным именем", ok)
		}
	}
	for _, bad := range []string{"../evil.dump", "x.tar.gz/y", "note.txt"} {
		if isBackupName(bad) {
			t.Errorf("%q не должно проходить", bad)
		}
	}
}
