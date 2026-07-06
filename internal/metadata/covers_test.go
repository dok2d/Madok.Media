package metadata

import (
	"bytes"
	"image/color"
	"testing"

	"github.com/disintegration/imaging"
)

// A missing variant must fall back to the requested size or LARGER before
// ever considering smaller files — an upscaled 128px fallback for a 512px
// request is what made covers look pixelated during lazy regeneration.
func TestFallbackSizesPreferLarger(t *testing.T) {
	cases := map[int][]int{
		128:  {128, 512, 1024},
		512:  {512, 1024, 128},
		1024: {1024, 512, 128},
	}
	for size, want := range cases {
		got := fallbackSizes(size)
		if len(got) != len(want) {
			t.Fatalf("fallbackSizes(%d) = %v, want %v", size, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("fallbackSizes(%d) = %v, want %v", size, got, want)
				break
			}
		}
	}
}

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
