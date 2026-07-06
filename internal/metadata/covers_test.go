package metadata

import (
	"bytes"
	"image/color"
	"testing"

	"github.com/disintegration/imaging"
)

func TestCoverGenerate(t *testing.T) {
	dir := t.TempDir()
	store, err := NewCoverStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Non-square source: variants must PRESERVE the 2:1 aspect (the old square
	// center-crop made video frames/posters render zoomed-in).
	src := imaging.New(800, 400, color.NRGBA{R: 10, G: 120, B: 200, A: 255})
	var buf bytes.Buffer
	if err := imaging.Encode(&buf, src, imaging.PNG); err != nil {
		t.Fatal(err)
	}

	if err := store.Generate("abc123", buf.Bytes()); err != nil {
		t.Fatalf("generate: %v", err)
	}

	for _, size := range CoverSizes {
		if !store.Has("abc123", size) {
			t.Errorf("missing cover variant %dpx", size)
			continue
		}
		img, err := imaging.Open(store.Path("abc123", size))
		if err != nil {
			t.Errorf("open %dpx: %v", size, err)
			continue
		}
		b := img.Bounds()
		wantW := size
		if wantW > 800 {
			wantW = 800 // Fit never upscales
		}
		if b.Dx() != wantW || b.Dy() != wantW/2 {
			t.Errorf("%dpx variant is %dx%d, want %dx%d (2:1 preserved)", size, b.Dx(), b.Dy(), wantW, wantW/2)
		}
	}
}
