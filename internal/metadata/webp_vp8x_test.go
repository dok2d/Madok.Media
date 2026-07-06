package metadata

import (
	"encoding/binary"
	"testing"
)

// vp8WebP is a complete 320×180 lossy WebP file (plain VP8, ffmpeg-generated).
const vp8WebP = "\x52\x49\x46\x46\xba\x00\x00\x00\x57\x45\x42\x50\x56\x50\x38\x20\xae\x00\x00\x00\x10\x10\x00\x9d\x01\x2a\x40\x01\xb4\x00\x3e\x91\x48\xa1\x4d\x25\xa4\x23\x22\x20\x28\x00\xb0\x12\x09\x69\x6e\xe1\x76\xb1\x1b\x40\x0a\x0c\x74\xe4\x3d\xf6\xc9\xc8\x7b\xed\x93\x90\xf7\xdb\x27\x21\xef\xb6\x4e\x43\xdf\x6c\x9c\x87\xbe\xd9\x39\x0f\x7d\xb2\x72\x1e\xfb\x64\xe4\x3d\xf6\xc9\xc8\x7b\xed\x93\x90\xf7\xdb\x27\x21\xef\xb6\x4e\x43\xdf\x6c\x9c\x87\xbe\xd9\x39\x0f\x7d\xb2\x72\x1e\xfb\x64\xe4\x3d\xf6\xc9\xc8\x7b\xed\x93\x90\xf7\xdb\x27\x21\xef\xb6\x4e\x43\xdf\x6c\x9c\x87\xbe\xd9\x39\x0f\x7d\xb2\x72\x1e\xfb\x64\xe4\x3d\xf6\xc9\xc8\x7b\xed\x93\x10\x00\xfe\xff\x9c\x20\xbf\xff\xf7\x38\x1f\xff\xb3\x81\xff\xfb\x38\x1f\xc7\x5f\xff\x87\x6e\x6c\x8b\x79\x2e\x5b\x87\x3b\xf0\x20\x00\x00\x00\x00\x00\x00"

// Real-world .webp files usually ship the extended VP8X container, which
// x/image/webp rejects with "non-Alpha VP8X is not implemented" — the exact
// error users hit uploading covers saved from the web. Build a VP8X file by
// re-wrapping a plain VP8 frame and make sure the decoder handles it.
func TestGenerateFromVP8XWebP(t *testing.T) {
	vp8 := []byte(vp8WebP)[12:] // "VP8 " chunk with payload

	vp8x := make([]byte, 0, len(vp8)+30)
	vp8x = append(vp8x, "RIFF"...)
	vp8x = binary.LittleEndian.AppendUint32(vp8x, uint32(4+8+10+len(vp8)))
	vp8x = append(vp8x, "WEBP"...)
	vp8x = append(vp8x, "VP8X"...)
	vp8x = binary.LittleEndian.AppendUint32(vp8x, 10)
	vp8x = append(vp8x, 0, 0, 0, 0) // no ICC/alpha/anim flags
	w, h := uint32(320), uint32(180)
	vp8x = append(vp8x, byte(w-1), byte((w-1)>>8), byte((w-1)>>16))
	vp8x = append(vp8x, byte(h-1), byte((h-1)>>8), byte((h-1)>>16))
	vp8x = append(vp8x, vp8...)

	store, err := NewCoverStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Generate("vp8x", vp8x); err != nil {
		t.Fatalf("VP8X webp rejected: %v", err)
	}
	if !store.Has("vp8x", 512) {
		t.Fatal("512 variant missing")
	}
}
