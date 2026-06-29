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

// Season directory: "s03", "S3", "season 3", "Сезон 3".
var seasonDirRegex = regexp.MustCompile(`(?i)^(?:s|season|сезон)[ ._-]*0*(\d{1,3})$`)

// Combined SxxEyy / 1x05 markers anywhere in a filename.
var sxxeyyRegex = regexp.MustCompile(`(?i)s0*(\d{1,3})[ ._-]*e0*(\d{1,3})`)
var nxnRegex = regexp.MustCompile(`(?i)\b0*(\d{1,3})x0*(\d{1,3})\b`)

// Episode-only markers in a filename: "e05", "ep05", "серия 5", or a leading
// number ("10 - Title", "042.mkv").
var episodeMarkRegex = regexp.MustCompile(`(?i)(?:e|ep|episode|серия)[ ._-]*0*(\d{1,3})`)
var leadingNumRegex = regexp.MustCompile(`^0*(\d{1,3})(?:\D|$)`)

type SeriesInfo struct {
	Title      string
	SeasonNum  int
	EpisodeNum int
}

// movieDirRegex matches a "Movie Title (Year)" directory name.
var movieDirRegex = regexp.MustCompile(`^(.*?)\s*\((\d{4})\)\s*$`)

// ParseSeriesPath parses a series episode path relative to mediaRoot in STRICT
// mode: it only treats a file as an episode given a strong signal — an SxxEyy /
// 1x05 marker in the filename, or a season-style directory component. This keeps
// ordinary movies whose names start with a number (e.g. "10 Cloverfield Lane")
// from being mistaken for episodes during automatic classification.
//
//	<root>/Adventure Time/s03/10.mp4
//	<root>/Adventure Time/Season 3/Adventure Time - S03E10 - Title.mkv
//
// The title is the series folder (the directory just under mediaRoot), so an
// intermediate parent (e.g. a "serials" container set as mediaRoot) doesn't leak
// into the name.
func ParseSeriesPath(baseDir, mediaRoot string) (*SeriesInfo, bool) {
	return parseSeries(baseDir, mediaRoot, false)
}

// ParseSeriesLenient is used when a directory is explicitly assigned to a series
// section: the section is authoritative, so a bare episode number (and a default
// season of 1) is accepted even without a season directory.
func ParseSeriesLenient(baseDir, mediaRoot string) (*SeriesInfo, bool) {
	return parseSeries(baseDir, mediaRoot, true)
}

func parseSeries(baseDir, mediaRoot string, lenient bool) (*SeriesInfo, bool) {
	root := strings.TrimRight(filepath.ToSlash(mediaRoot), "/")
	rel := strings.TrimPrefix(filepath.ToSlash(baseDir), root+"/")
	if rel == "" || rel == filepath.ToSlash(baseDir) {
		return nil, false
	}

	parts := strings.Split(rel, "/")
	fileName := parts[len(parts)-1]
	dirs := parts[:len(parts)-1] // directory components under root

	season, episode := 0, 0
	// 1) SxxEyy / 1x05 anywhere in the filename gives both at once (strong signal).
	if m := sxxeyyRegex.FindStringSubmatch(fileName); m != nil {
		season, episode = atoi(m[1]), atoi(m[2])
	} else if m := nxnRegex.FindStringSubmatch(fileName); m != nil {
		season, episode = atoi(m[1]), atoi(m[2])
	}

	// 2) Season from a season-style directory component (also a strong signal).
	hasSeasonDir := false
	if season == 0 {
		for _, d := range dirs {
			if m := seasonDirRegex.FindStringSubmatch(d); m != nil {
				season = atoi(m[1])
				hasSeasonDir = true
				break
			}
		}
	}

	// Without a strong signal, only proceed in lenient mode (assigned series
	// section); strict mode bails so movies aren't misclassified.
	if episode == 0 && season == 0 && !lenient {
		return nil, false
	}

	// 3) Episode from explicit marker, else a leading number in the filename.
	if episode == 0 {
		if m := episodeMarkRegex.FindStringSubmatch(fileName); m != nil {
			episode = atoi(m[1])
		} else if m := leadingNumRegex.FindStringSubmatch(fileName); m != nil {
			episode = atoi(m[1])
		}
	}
	if episode == 0 {
		return nil, false // no episode number → can't place it
	}

	// Strict mode also requires a season directory when there was no SxxEyy.
	if !lenient && !hasSeasonDir && season == 0 {
		return nil, false
	}
	if season == 0 {
		season = 1
	}

	// Title = the series folder: first directory under root that isn't a season
	// folder. Falls back to the root's own base name when files sit right under
	// the series dir (e.g. mediaRoot is the series folder itself).
	title := ""
	for _, d := range dirs {
		if seasonDirRegex.MatchString(d) {
			break
		}
		title = d
		break
	}
	if title == "" {
		title = filepath.Base(root)
	}
	title = strings.TrimSpace(strings.ReplaceAll(title, "_", " "))

	return &SeriesInfo{Title: title, SeasonNum: season, EpisodeNum: episode}, true
}

// atoi parses a small decimal string captured by the season/episode regexes.
func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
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
