package scanner

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
)

func TestComputeHashHead(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a file with known content
	content := []byte("Hello, this is a test file for hash head computation. It should be longer than 1MB or close to it.")
	testContent := make([]byte, 1<<20+100) // slightly more than 1 MB
	copy(testContent, content)
	copy(testContent[len(content):], "padding data repeated many times to fill up space beyond one megabyte boundary")
	for i := len(content); i < len(testContent); i++ {
		testContent[i] = byte(i % 256)
	}

	filePath := filepath.Join(tmpDir, "testfile.mp3")
	if err := os.WriteFile(filePath, testContent, 0644); err != nil {
		t.Fatal(err)
	}

	hash := computeHashHead(filePath)
	if hash == nil {
		t.Fatal("expected non-nil hash")
	}

	expected := sha256.Sum256(testContent[:1<<20])
	if string(hash) != string(expected[:]) {
		t.Errorf("hash mismatch: got %x, want %x", hash, expected)
	}
}

func TestComputeHashHead_Empty(t *testing.T) {
	tmpDir := t.TempDir()

	emptyFile := filepath.Join(tmpDir, "empty.flac")
	os.WriteFile(emptyFile, []byte{}, 0644)

	hash := computeHashHead(emptyFile)
	if hash != nil {
		t.Errorf("expected nil hash for empty file, got %x", hash)
	}
}
