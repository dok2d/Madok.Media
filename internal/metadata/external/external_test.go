package external

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

func testLog() *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestMusicBrainzLookup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"recordings":[{"id":"rec-1","title":"Song","releases":[{"id":"rel-1","title":"Album"}],"tags":[{"name":"rock","count":5},{"name":"pop","count":2}]}]}`))
	}))
	defer srv.Close()

	mb := NewMusicBrainz(NewCache(nil), testLog())
	mb.baseURL = srv.URL

	res, err := mb.Lookup(context.Background(), "Artist", "Song")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if !res.Found {
		t.Fatal("expected a match")
	}
	if res.Genre != "rock" {
		t.Errorf("genre = %q, want rock (highest-voted tag)", res.Genre)
	}
	if res.ExternalIDs["musicbrainz_recording"] != "rec-1" {
		t.Errorf("recording id = %q", res.ExternalIDs["musicbrainz_recording"])
	}
}

func TestHTTPRetryThenSuccess(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Write([]byte(`{"recordings":[]}`))
	}))
	defer srv.Close()

	mb := NewMusicBrainz(NewCache(nil), testLog())
	mb.baseURL = srv.URL
	res, err := mb.Lookup(context.Background(), "A", "B")
	if err != nil {
		t.Fatalf("expected success after retries: %v", err)
	}
	if res.Found {
		t.Error("expected no recordings")
	}
	if atomic.LoadInt32(&calls) != 3 {
		t.Errorf("expected 3 attempts (2 failures + 1 success), got %d", calls)
	}
}

func TestTMDBDisabledWithoutKey(t *testing.T) {
	tmdb := NewTMDB(NewCache(nil), "", testLog())
	if tmdb.Enabled() {
		t.Error("TMDB should be disabled without an API key")
	}
	res, err := tmdb.LookupMovie(context.Background(), "Blade Runner", 1982)
	if err != nil {
		t.Errorf("disabled client should not error: %v", err)
	}
	if res.Found {
		t.Error("disabled client should not find anything")
	}
}

func TestTMDBLookup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"results":[{"id":78,"title":"Blade Runner","overview":"A blade runner...","poster_path":"/poster.jpg","release_date":"1982-06-25"}]}`))
	}))
	defer srv.Close()

	tmdb := NewTMDB(NewCache(nil), "test-key", testLog())
	tmdb.baseURL = srv.URL
	res, err := tmdb.LookupMovie(context.Background(), "Blade Runner", 1982)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if !res.Found || res.Description == "" {
		t.Errorf("expected a found movie with description, got %+v", res)
	}
	if res.CoverURL == "" {
		t.Error("expected a poster cover URL")
	}
}
