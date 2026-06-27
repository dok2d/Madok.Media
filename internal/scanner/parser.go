package scanner

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ──────────────── .empty directory marker ────────────────

const emptyMarker = ".empty"

// isDirEmpty returns true if a directory contains an `.empty` file at its root.
func isDirEmpty(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, emptyMarker))
	return err == nil && info.Mode().IsRegular()
}

// ──────────────── Series path parser ────────────────

var seasonRegex = regexp.MustCompile(`^s(\d{1,2})$`)
var episodeRegex = regexp.MustCompile(`^(\d{1,3})(?:\.\w+)?$`) // e.g. "10", "10.mkv", "042.mp4"

type SeriesInfo struct {
	Title      string
	SeasonNum  int
	EpisodeNum int
}

// movieDirRegex matches a "Movie Title (Year)" directory name.
var movieDirRegex = regexp.MustCompile(`^(.*?)\s*\((\d{4})\)\s*$`)

// ParseSeriesPath attempts to parse a series path like:
//
//	/opt/media/video/Adventure Time/s03/10.mp4 → Title="Adventure Time", Season=3, Episode=10
//
// Returns false if the path doesn't match the expected pattern.
func ParseSeriesPath(baseDir, mediaRoot string) (*SeriesInfo, bool) {
	rel := strings.TrimPrefix(baseDir, mediaRoot+"/")
	if rel == "" || rel == baseDir {
		return nil, false
	}

	parts := strings.Split(rel, "/")
	if len(parts) < 2 {
		return nil, false
	}

	titleParts := parts[:len(parts)-2]
	// Normalise the series name: directory separators and underscores → spaces
	// (so "Adventure_Time" → "Adventure Time").
	title := strings.ReplaceAll(strings.Join(titleParts, " "), "_", " ")
	title = strings.TrimSpace(title)

	dirName := parts[len(parts)-2]
	fileName := parts[len(parts)-1]

	m := seasonRegex.FindStringSubmatch(dirName)
	if m == nil {
		return nil, false
	}

	var seasonNum int
	for _, c := range m[1] {
		seasonNum = seasonNum*10 + int(c-'0')
	}

	em := episodeRegex.FindStringSubmatch(fileName)
	if em == nil {
		return nil, false
	}

	var epNum int
	for _, c := range em[1] {
		epNum = epNum*10 + int(c-'0')
	}

	return &SeriesInfo{
		Title:      title,
		SeasonNum:  seasonNum,
		EpisodeNum: epNum,
	}, true
}

// MovieTitleFromPath derives a movie title (and optional year) from the
// containing directory, expected to be "Movie Title (Year)" (SPEC §16.1).
// Falls back to the filename when the movie sits directly under the video root.
func MovieTitleFromPath(filePath, videoRoot string) (title string, year int) {
	dir := filepath.Dir(filePath)
	if filepath.Clean(dir) == filepath.Clean(videoRoot) {
		return filenameWithoutExt(filePath), 0
	}
	name := strings.ReplaceAll(filepath.Base(dir), "_", " ")
	if m := movieDirRegex.FindStringSubmatch(name); m != nil {
		y, _ := strconv.Atoi(m[2])
		return strings.TrimSpace(m[1]), y
	}
	return strings.TrimSpace(name), 0
}

// filenameWithoutExt returns the base filename with its extension removed.
func filenameWithoutExt(p string) string {
	b := filepath.Base(p)
	return strings.TrimSuffix(b, filepath.Ext(b))
}

// ParseAudioPath parses a file path into artist/album components.
// Expected input: /opt/media/audio/Artist Name/Album Title/01 - Track.flac
// Returns the directory structure above the file as artist/album.
func ParseAudioPath(filePath, mediaRoot string) (artist, album string) {
	dir := filepath.Dir(filePath)
	rel := strings.TrimPrefix(dir, mediaRoot+"/")
	if rel == "" || rel == dir {
		return "", ""
	}

	parts := strings.Split(rel, "/")
	if len(parts) < 2 {
		return parts[0], "" // single-level: just artist, no album
	}
	return parts[0], strings.Join(parts[1:], " ")
}
