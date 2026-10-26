package streaming

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func box(typ string, payload int) []byte {
	b := make([]byte, 8+payload)
	binary.BigEndian.PutUint32(b, uint32(8+payload))
	copy(b[4:], typ)
	return b
}

// largeMdat — mdat с 64-битным размером (как у файлов > 4 ГБ); payload не пишем,
// обход до него и не дойдёт либо остановится на нём самом.
func largeMdat() []byte {
	b := make([]byte, 16)
	binary.BigEndian.PutUint32(b, 1)
	copy(b[4:], "mdat")
	binary.BigEndian.PutUint64(b[8:], 10_133_138_699)
	return b
}

func TestMoovBeforeMdat(t *testing.T) {
	join := func(parts ...[]byte) *bytes.Reader { return bytes.NewReader(bytes.Join(parts, nil)) }
	cases := []struct {
		name string
		r    *bytes.Reader
		want bool
	}{
		{"faststart", join(box("ftyp", 20), box("moov", 100), box("mdat", 50)), true},
		{"moov в конце", join(box("ftyp", 20), box("mdat", 50), box("moov", 100)), false},
		{"64-битный mdat первым", join(box("ftyp", 20), largeMdat()), false},
		{"free перед moov", join(box("ftyp", 20), box("free", 4), box("moov", 10)), true},
		{"пусто", join(), false},
		{"битый размер", join([]byte{0, 0, 0, 3, 'f', 't', 'y', 'p'}), false},
	}
	for _, c := range cases {
		if got := moovBeforeMdat(c.r); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestProgressiveOKByExt(t *testing.T) {
	dir := t.TempDir()
	mkv := filepath.Join(dir, "a.MKV")
	if err := os.WriteFile(mkv, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !progressiveOK(mkv) {
		t.Error("mkv должен считаться прогрессивным")
	}
	avi := filepath.Join(dir, "a.avi")
	if err := os.WriteFile(avi, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if progressiveOK(avi) {
		t.Error("avi — неизвестно, не прогрессивный")
	}
	mp4 := filepath.Join(dir, "a.mp4")
	if err := os.WriteFile(mp4, bytes.Join([][]byte{box("ftyp", 20), box("moov", 8), box("mdat", 8)}, nil), 0o644); err != nil {
		t.Fatal(err)
	}
	if !progressiveOK(mp4) {
		t.Error("faststart mp4 должен быть прогрессивным")
	}
}
