package metadata

// ContainerCovers fetches posters for series containers (and their seasons)
// from the TVMaze API — free and keyless (https://api.tvmaze.com). Images are
// stored in the shared CoverStore keyed by the CONTAINER id, which is exactly
// what the UI already requests (/api/v1/covers/{container_id}), so covers
// appear without any frontend changes.
//
// Matching is conservative, mirroring the artist-portraits fetcher: a show is
// accepted only when TVMaze's name equals ours case-insensitively. Containers
// the source doesn't know are stamped cover_fetched_at and retried after two
// weeks. TVMaze allows ~20 req/10s; a 600 ms pause keeps us far below.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	tvmazeSearchURL     = "https://api.tvmaze.com/singlesearch/shows"
	tvmazeShowURL       = "https://api.tvmaze.com/shows"
	containerCoverPause = 600 * time.Millisecond
	containerCoverRetry = "14 days"
	containerCoverBatch = 60 // series per pass (each may cost 2-3 requests)
)

type ContainerCovers struct {
	pool    *pgxpool.Pool
	log     *slog.Logger
	covers  *CoverStore
	client  *http.Client
	running atomic.Bool
}

func NewContainerCovers(pool *pgxpool.Pool, log *slog.Logger, covers *CoverStore) *ContainerCovers {
	return &ContainerCovers{
		pool:   pool,
		log:    log,
		covers: covers,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

type tvmazeImage struct {
	Original string `json:"original"`
	Medium   string `json:"medium"`
}

func (i *tvmazeImage) url() string {
	if i == nil {
		return ""
	}
	if i.Original != "" {
		return i.Original
	}
	return i.Medium
}

type tvmazeShow struct {
	ID    int64        `json:"id"`
	Name  string       `json:"name"`
	Image *tvmazeImage `json:"image"`
}

type tvmazeSeason struct {
	Number int          `json:"number"`
	Image  *tvmazeImage `json:"image"`
}

// RunOnce processes one batch of coverless series containers. Returns how many
// covers (series + seasons) were stored.
func (c *ContainerCovers) RunOnce(ctx context.Context) (int, error) {
	if !c.running.CompareAndSwap(false, true) {
		return 0, nil
	}
	defer c.running.Store(false)

	rows, err := c.pool.Query(ctx, `
		SELECT vc.id, vc.title FROM video_container vc
		WHERE vc.label = 'series' AND vc.parent_id IS NULL
		  AND vc.cover_id IS NULL
		  AND (vc.cover_fetched_at IS NULL OR vc.cover_fetched_at < now() - interval '`+containerCoverRetry+`')
		ORDER BY vc.cover_fetched_at ASC NULLS FIRST, vc.title
		LIMIT $1`, containerCoverBatch)
	if err != nil {
		return 0, fmt.Errorf("query coverless series: %w", err)
	}
	type row struct{ id, title string }
	var batch []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.title); err != nil {
			rows.Close()
			return 0, err
		}
		batch = append(batch, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	stored := 0
	for _, r := range batch {
		if ctx.Err() != nil {
			return stored, ctx.Err()
		}
		// A cover may already exist in the store (admin upload) — just stamp.
		if c.covers.Has(r.id, 512) {
			c.stamp(ctx, r.id)
			continue
		}
		n, err := c.fetchSeries(ctx, r.id, r.title)
		if err != nil {
			if isTransportError(err) {
				c.log.Warn("tvmaze unreachable; aborting this pass", "error", err)
				return stored, nil
			}
			c.log.Debug("series cover fetch failed", "series", r.title, "error", err)
		}
		stored += n
		c.stamp(ctx, r.id) // found or definitively unknown — rotate out of the batch
		select {
		case <-ctx.Done():
			return stored, ctx.Err()
		case <-time.After(containerCoverPause):
		}
	}
	if len(batch) > 0 {
		c.log.Info("container covers pass finished", "series_checked", len(batch), "covers_stored", stored)
	}
	return stored, nil
}

func (c *ContainerCovers) stamp(ctx context.Context, id string) {
	_, _ = c.pool.Exec(ctx, `UPDATE video_container SET cover_fetched_at = now() WHERE id = $1`, id)
}

// fetchSeries resolves the show, stores its poster, then walks the season
// sub-containers and stores per-season posters where TVMaze has them.
func (c *ContainerCovers) fetchSeries(ctx context.Context, containerID, title string) (int, error) {
	show, err := c.lookupShow(ctx, title)
	if err != nil || show == nil {
		return 0, err
	}
	stored := 0
	if u := show.Image.url(); u != "" {
		if img, err := c.download(ctx, u); err == nil {
			if err := c.covers.Generate(containerID, img); err == nil {
				stored++
			}
		}
	}

	// Season posters for child containers missing a cover; matched by ordinal.
	kids, err := c.seasonChildren(ctx, containerID)
	if err != nil || len(kids) == 0 {
		return stored, err
	}
	select {
	case <-ctx.Done():
		return stored, ctx.Err()
	case <-time.After(containerCoverPause):
	}
	seasons, err := c.showSeasons(ctx, show.ID)
	if err != nil {
		return stored, err
	}
	byNum := map[int]string{}
	for _, sn := range seasons {
		if u := sn.Image.url(); u != "" {
			byNum[sn.Number] = u
		}
	}
	for _, k := range kids {
		u, ok := byNum[k.ordinal]
		if !ok || c.covers.Has(k.id, 512) {
			c.stamp(ctx, k.id)
			continue
		}
		if img, err := c.download(ctx, u); err == nil {
			if err := c.covers.Generate(k.id, img); err == nil {
				stored++
			}
		}
		c.stamp(ctx, k.id)
		select {
		case <-ctx.Done():
			return stored, ctx.Err()
		case <-time.After(containerCoverPause):
		}
	}
	return stored, nil
}

type seasonChild struct {
	id      string
	ordinal int
}

func (c *ContainerCovers) seasonChildren(ctx context.Context, parentID string) ([]seasonChild, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT id, ordinal FROM video_container
		WHERE parent_id = $1 AND label = 'season' AND cover_id IS NULL
		ORDER BY ordinal`, parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []seasonChild
	for rows.Next() {
		var k seasonChild
		if err := rows.Scan(&k.id, &k.ordinal); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// lookupShow returns the confidently matched show (nil = not found).
func (c *ContainerCovers) lookupShow(ctx context.Context, title string) (*tvmazeShow, error) {
	var show tvmazeShow
	status, err := c.getJSON(ctx, tvmazeSearchURL+"?q="+url.QueryEscape(title), &show)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if !strings.EqualFold(strings.TrimSpace(show.Name), strings.TrimSpace(title)) {
		return nil, nil // singlesearch's best guess isn't our title — too risky
	}
	return &show, nil
}

func (c *ContainerCovers) showSeasons(ctx context.Context, showID int64) ([]tvmazeSeason, error) {
	var seasons []tvmazeSeason
	if _, err := c.getJSON(ctx, fmt.Sprintf("%s/%d/seasons", tvmazeShowURL, showID), &seasons); err != nil {
		return nil, err
	}
	return seasons, nil
}

func (c *ContainerCovers) getJSON(ctx context.Context, u string, out interface{}) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return resp.StatusCode, nil
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return resp.StatusCode, errors.New("tvmaze rate limited")
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("tvmaze status %d", resp.StatusCode)
	}
	return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

func (c *ContainerCovers) download(ctx context.Context, imgURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imgURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, artistImageMaxSize))
	if err != nil {
		return nil, err
	}
	if len(data) < 1024 {
		return nil, fmt.Errorf("image too small (%d bytes)", len(data))
	}
	return data, nil
}
