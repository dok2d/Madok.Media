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

	// Build a non-square source image to exercise center-crop.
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
		if b.Dx() != size || b.Dy() != size {
			t.Errorf("%dpx variant is %dx%d, want square %d", size, b.Dx(), b.Dy(), size)
		}
	}
}
