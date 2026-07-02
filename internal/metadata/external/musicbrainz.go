package external

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"
)

// MusicBrainz looks up recordings; it needs no API token (only a User-Agent).
type MusicBrainz struct {
	http    *httpClient
	cache   *Cache
	baseURL string
	ttl     time.Duration
}

func NewMusicBrainz(cache *Cache, log *slog.Logger) *MusicBrainz {
	hc := newHTTPClient(log)
	hc.minInterval = 1100 * time.Millisecond // MusicBrainz ToS: ≤1 req/s
	return &MusicBrainz{
		http:    hc,
		cache:   cache,
		baseURL: "https://musicbrainz.org/ws/2",
		ttl:     30 * 24 * time.Hour,
	}
}

// Enabled is always true (no token required).
func (m *MusicBrainz) Enabled() bool { return true }

type mbResponse struct {
	Recordings []struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		Releases []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"releases"`
		Tags []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		} `json:"tags"`
	} `json:"recordings"`
}

// lucene escapes the two characters that would break a quoted Lucene phrase.
// A stray '"' in a title (e.g. `Song "Live"`) otherwise yields HTTP 400 and the
// track fails enrichment on every run.
func lucene(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, `"`, `\"`)
}

// Lookup finds a recording by artist + title.
func (m *MusicBrainz) Lookup(ctx context.Context, artist, title string) (Result, error) {
	query := fmt.Sprintf(`recording:"%s" AND artist:"%s"`, lucene(title), lucene(artist))
	endpoint := fmt.Sprintf("%s/recording/?query=%s&fmt=json&limit=1", m.baseURL, url.QueryEscape(query))

	cacheKey := "recording:" + artist + "|" + title
	body, ok := m.cache.Get(ctx, "musicbrainz", cacheKey)
	if !ok {
		var err error
		body, err = m.http.getJSON(ctx, endpoint, nil)
		if err != nil {
			return Result{}, fmt.Errorf("musicbrainz lookup: %w", err)
		}
		m.cache.Put(ctx, "musicbrainz", cacheKey, body, m.ttl)
	}

	var resp mbResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return Result{}, fmt.Errorf("parse musicbrainz response: %w", err)
	}
	if len(resp.Recordings) == 0 {
		return Result{Found: false}, nil
	}

	rec := resp.Recordings[0]
	res := Result{Found: true, ExternalIDs: map[string]string{"musicbrainz_recording": rec.ID}}
	if len(rec.Releases) > 0 {
		res.ExternalIDs["musicbrainz_release"] = rec.Releases[0].ID
	}
	// Most-voted tag becomes the genre.
	best := 0
	for _, tag := range rec.Tags {
		if tag.Count > best {
			best = tag.Count
			res.Genre = tag.Name
		}
	}
	return res, nil
}
