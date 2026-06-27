package external

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"time"
)

// TMDB looks up movies/series. It is disabled when no API key is configured.
type TMDB struct {
	http     *httpClient
	cache    *Cache
	apiKey   string
	baseURL  string
	imageURL string
	ttl      time.Duration
}

func NewTMDB(cache *Cache, apiKey string, log *slog.Logger) *TMDB {
	return &TMDB{
		http:     newHTTPClient(log),
		cache:    cache,
		apiKey:   apiKey,
		baseURL:  "https://api.themoviedb.org/3",
		imageURL: "https://image.tmdb.org/t/p/w780",
		ttl:      30 * 24 * time.Hour,
	}
}

// Enabled reports whether an API key was supplied.
func (t *TMDB) Enabled() bool { return t.apiKey != "" }

type tmdbSearch struct {
	Results []struct {
		ID          int    `json:"id"`
		Title       string `json:"title"`
		Overview    string `json:"overview"`
		PosterPath  string `json:"poster_path"`
		ReleaseDate string `json:"release_date"`
	} `json:"results"`
}

// LookupMovie searches a movie by title (and optional year).
func (t *TMDB) LookupMovie(ctx context.Context, title string, year int) (Result, error) {
	if !t.Enabled() {
		return Result{}, nil
	}
	q := url.Values{}
	q.Set("api_key", t.apiKey)
	q.Set("query", title)
	if year > 0 {
		q.Set("year", fmt.Sprintf("%d", year))
	}
	endpoint := fmt.Sprintf("%s/search/movie?%s", t.baseURL, q.Encode())

	cacheKey := fmt.Sprintf("movie:%s:%d", title, year)
	body, ok := t.cache.Get(ctx, "tmdb", cacheKey)
	if !ok {
		var err error
		body, err = t.http.getJSON(ctx, endpoint, nil)
		if err != nil {
			return Result{}, fmt.Errorf("tmdb lookup: %w", err)
		}
		t.cache.Put(ctx, "tmdb", cacheKey, body, t.ttl)
	}

	var resp tmdbSearch
	if err := json.Unmarshal(body, &resp); err != nil {
		return Result{}, fmt.Errorf("parse tmdb response: %w", err)
	}
	if len(resp.Results) == 0 {
		return Result{Found: false}, nil
	}
	m := resp.Results[0]
	res := Result{
		Found:       true,
		Description: m.Overview,
		ExternalIDs: map[string]string{"tmdb": fmt.Sprintf("%d", m.ID)},
	}
	if m.PosterPath != "" {
		res.CoverURL = t.imageURL + m.PosterPath
	}
	return res, nil
}
