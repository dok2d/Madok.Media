// Package lastfm implements stage 14: Last.fm scrobbling (now-playing +
// scrobble) with a per-user session key and an offline retry queue.
package lastfm

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Scrobble is one play to be submitted.
type Scrobble struct {
	Artist    string
	Track     string
	Album     string
	Duration  int
	Timestamp int64 // unix seconds of track start
}

// ShouldScrobble applies Last.fm's official rule: the track must be longer than
// 30s, and played for at least half its length OR at least 4 minutes. For
// unknown durations (live/radio) fall back to a played≥4min heuristic.
func ShouldScrobble(playedSeconds, durationSeconds float64) bool {
	if durationSeconds <= 0 {
		return playedSeconds >= 240
	}
	if durationSeconds <= 30 {
		return false // too short to ever scrobble per spec
	}
	return playedSeconds >= durationSeconds/2 || playedSeconds >= 240
}

// Client talks to the Last.fm API. Enabled() is false without credentials.
type Client struct {
	apiKey  string
	secret  string
	baseURL string
	http    *http.Client
}

func NewClient(apiKey, secret string) *Client {
	return &Client{
		apiKey:  apiKey,
		secret:  secret,
		baseURL: "https://ws.audioscrobbler.com/2.0/",
		http:    &http.Client{Timeout: 5 * time.Second},
	}
}

func (c *Client) Enabled() bool  { return c.apiKey != "" && c.secret != "" }
func (c *Client) APIKey() string { return c.apiKey }

// sign computes api_sig: md5 of sorted name+value pairs (excluding format/callback)
// concatenated with the shared secret.
func (c *Client) sign(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k == "format" || k == "callback" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(params[k])
	}
	b.WriteString(c.secret)
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// call signs and POSTs a form-encoded request, returning the parsed JSON.
func (c *Client) call(ctx context.Context, params map[string]string) (map[string]any, error) {
	params["api_key"] = c.apiKey
	params["api_sig"] = c.sign(params)
	params["format"] = "json"

	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out map[string]any
	decErr := json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode >= 500 {
		return nil, fmt.Errorf("lastfm server error %d", resp.StatusCode)
	}
	if resp.StatusCode != 200 {
		return out, fmt.Errorf("lastfm error %d", resp.StatusCode)
	}
	// A 200 with an unparseable body must NOT be treated as a confirmed scrobble
	// (that would delete the queued item); surface it as a retryable error.
	if decErr != nil {
		return nil, fmt.Errorf("lastfm: decode 200 response: %w", decErr)
	}
	if errCode, ok := out["error"]; ok {
		return out, fmt.Errorf("lastfm api error %v: %v", errCode, out["message"])
	}
	return out, nil
}

// GetSession exchanges a request token for a permanent session key.
func (c *Client) GetSession(ctx context.Context, token string) (string, error) {
	out, err := c.call(ctx, map[string]string{"method": "auth.getSession", "token": token})
	if err != nil {
		return "", err
	}
	sess, _ := out["session"].(map[string]any)
	key, _ := sess["key"].(string)
	if key == "" {
		return "", fmt.Errorf("no session key in response")
	}
	return key, nil
}

// UpdateNowPlaying announces the current track.
func (c *Client) UpdateNowPlaying(ctx context.Context, sessionKey string, s Scrobble) error {
	params := map[string]string{
		"method": "track.updateNowPlaying",
		"sk":     sessionKey,
		"artist": s.Artist,
		"track":  s.Track,
	}
	if s.Album != "" {
		params["album"] = s.Album
	}
	if s.Duration > 0 {
		params["duration"] = strconv.Itoa(s.Duration)
	}
	_, err := c.call(ctx, params)
	return err
}

// Scrobble submits up to 50 plays in one batch.
func (c *Client) Scrobble(ctx context.Context, sessionKey string, items []Scrobble) error {
	if len(items) == 0 {
		return nil
	}
	params := map[string]string{"method": "track.scrobble", "sk": sessionKey}
	for i, s := range items {
		params[fmt.Sprintf("artist[%d]", i)] = s.Artist
		params[fmt.Sprintf("track[%d]", i)] = s.Track
		params[fmt.Sprintf("timestamp[%d]", i)] = strconv.FormatInt(s.Timestamp, 10)
		if s.Album != "" {
			params[fmt.Sprintf("album[%d]", i)] = s.Album
		}
		if s.Duration > 0 {
			params[fmt.Sprintf("duration[%d]", i)] = strconv.Itoa(s.Duration)
		}
	}
	_, err := c.call(ctx, params)
	return err
}

// AuthURL builds the user-facing Last.fm authorization URL.
func (c *Client) AuthURL(callback string) string {
	return fmt.Sprintf("https://www.last.fm/api/auth/?api_key=%s&cb=%s", url.QueryEscape(c.apiKey), url.QueryEscape(callback))
}
