package scanner

import (
	"path/filepath"
	"strings"
)

// ParsedContainer is one grouping level derived from a path (series, season, …).
type ParsedContainer struct {
	Label   string // 'series' | 'season' | 'channel'
	Title   string
	Ordinal int
}

// ParsedVideo is the structure a section's parser derives from a file path:
// zero or more containers (top→leaf), the item title, its ordinal within the
// leaf container, and an optional year. Pure/deterministic — the section's
// parser is the single source of truth, no path heuristics elsewhere.
type ParsedVideo struct {
	Containers []ParsedContainer
	Title      string
	Ordinal    int
	Year       int
}

// ParseVideo applies a section's parser to a file path, relative to the assigned
// section directory (sectionRoot), so container names aren't polluted by the
// folders above the section.
func ParseVideo(parser, filePath, sectionRoot string) ParsedVideo {
	switch parser {
	case "series":
		return parseSeriesContainers(filePath, sectionRoot)
	case "channel":
		return parseChannel(filePath, sectionRoot)
	case "movie":
		title, year := MovieTitleFromPath(filePath, sectionRoot)
		return ParsedVideo{Title: title, Year: year}
	default: // "flat"
		return ParsedVideo{Title: filenameWithoutExt(filePath)}
	}
}

// parseSeriesContainers groups by [series]→[season] and numbers the episode.
func parseSeriesContainers(filePath, sectionRoot string) ParsedVideo {
	if si, ok := ParseSeriesLenient(filePath, sectionRoot); ok {
		return ParsedVideo{
			Containers: []ParsedContainer{
				{Label: "series", Title: si.Title},
				{Label: "season", Title: seasonTitle(si.SeasonNum), Ordinal: si.SeasonNum},
			},
			Title:   filenameWithoutExt(filePath), // tag title may override in the indexer
			Ordinal: si.EpisodeNum,
		}
	}
	// No episode number: keep the file under a series container (first folder
	// under the section root, else the root itself) so nothing is lost.
	series := firstSegment(filePath, sectionRoot)
	return ParsedVideo{
		Containers: []ParsedContainer{{Label: "series", Title: series}},
		Title:      filenameWithoutExt(filePath),
	}
}

// parseChannel groups by the first folder under the section root (the channel).
func parseChannel(filePath, sectionRoot string) ParsedVideo {
	ch := firstSegment(filePath, sectionRoot)
	return ParsedVideo{
		Containers: []ParsedContainer{{Label: "channel", Title: ch}},
		Title:      filenameWithoutExt(filePath),
	}
}

func seasonTitle(n int) string {
	if n <= 0 {
		n = 1
	}
	return "Сезон " + itoa(n)
}

// firstSegment returns the first path component under sectionRoot (normalised),
// or the root's base name when the file sits directly under it.
func firstSegment(filePath, sectionRoot string) string {
	root := strings.TrimRight(filepath.ToSlash(sectionRoot), "/")
	rel := strings.TrimPrefix(filepath.ToSlash(filePath), root+"/")
	parts := strings.Split(rel, "/")
	if len(parts) >= 2 {
		return strings.TrimSpace(strings.ReplaceAll(parts[0], "_", " "))
	}
	return strings.TrimSpace(strings.ReplaceAll(filepath.Base(root), "_", " "))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
