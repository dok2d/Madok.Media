package catalog

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// InfoField is one labelled value in the "About file" modal.
type InfoField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// FileInfo is the full DB picture of one leaf file (track or video item).
type FileInfo struct {
	Title  string      `json:"title"`
	Fields []InfoField `json:"fields"`
}

// rowInfo dumps every column of a single row as ordered name/value fields — a
// generic "everything the DB knows" view. table is a fixed literal (never user
// input). tsvector/search columns are skipped and long/binary values trimmed.
func (s *Store) rowInfo(ctx context.Context, table, id string) ([]InfoField, error) {
	rows, err := s.pool.Query(ctx, "SELECT * FROM "+table+" WHERE id = $1", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, fmt.Errorf("not found")
	}
	fds := rows.FieldDescriptions()
	vals, err := rows.Values()
	if err != nil {
		return nil, err
	}
	out := make([]InfoField, 0, len(fds))
	for i, fd := range fds {
		name := string(fd.Name)
		if strings.Contains(name, "tsv") || strings.Contains(name, "search") {
			continue // generated full-text columns are noise here
		}
		out = append(out, InfoField{Name: name, Value: formatValue(vals[i])})
	}
	return out, nil
}

func formatValue(v interface{}) string {
	switch t := v.(type) {
	case nil:
		return "—"
	case []byte:
		return trimLong(hex.EncodeToString(t))
	case [16]byte: // uuid
		return fmt.Sprintf("%x-%x-%x-%x-%x", t[0:4], t[4:6], t[6:8], t[8:10], t[10:16])
	case time.Time:
		return t.Format("2006-01-02 15:04:05 MST")
	case string:
		return trimLong(t)
	default:
		return trimLong(fmt.Sprint(t))
	}
}

func trimLong(s string) string {
	const max = 500
	if len(s) > max {
		return s[:max] + "…"
	}
	if s == "" {
		return "—"
	}
	return s
}

func (s *Store) adminTrackInfo(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	fields, err := s.rowInfo(ctx, "tracks", id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "track not found")
		return
	}
	// Resolve human-readable names for the id columns.
	var title, artist, album, genre, section string
	_ = s.pool.QueryRow(ctx, `
		SELECT t.title, COALESCE(ar.name,''), COALESCE(al.title,''), COALESCE(g.name,''), COALESCE(se.name,'')
		FROM tracks t
		LEFT JOIN artists ar ON ar.id = t.artist_id
		LEFT JOIN albums al ON al.id = t.album_id
		LEFT JOIN genres g ON g.id = t.genre_id
		LEFT JOIN sections se ON se.id = t.section_id
		WHERE t.id = $1`, id).Scan(&title, &artist, &album, &genre, &section)
	fields = append(fields,
		InfoField{Name: "artist_name", Value: orDash(artist)},
		InfoField{Name: "album_title", Value: orDash(album)},
		InfoField{Name: "genre_name", Value: orDash(genre)},
		InfoField{Name: "section_name", Value: orDash(section)},
	)
	writeJSON(w, http.StatusOK, FileInfo{Title: title, Fields: fields})
}

func (s *Store) adminItemInfo(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	fields, err := s.rowInfo(ctx, "video_item", id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "item not found")
		return
	}
	var title, section, container string
	_ = s.pool.QueryRow(ctx, `
		SELECT vi.title, COALESCE(se.name,''), COALESCE(vc.title,'')
		FROM video_item vi
		LEFT JOIN sections se ON se.id = vi.section_id
		LEFT JOIN video_container vc ON vc.id = vi.container_id
		WHERE vi.id = $1`, id).Scan(&title, &section, &container)
	fields = append(fields,
		InfoField{Name: "section_name", Value: orDash(section)},
		InfoField{Name: "container_title", Value: orDash(container)},
	)
	// Embedded streams (audio/subtitle) as one field each.
	if rows, err := s.pool.Query(ctx,
		`SELECT kind, COALESCE(language,''), COALESCE(codec,''), is_default FROM video_streams WHERE item_id = $1 ORDER BY kind, index`, id); err == nil {
		i := 0
		for rows.Next() {
			var kind, lang, codec string
			var def bool
			if rows.Scan(&kind, &lang, &codec, &def) == nil {
				i++
				parts := []string{kind}
				if lang != "" {
					parts = append(parts, lang)
				}
				if codec != "" {
					parts = append(parts, codec)
				}
				if def {
					parts = append(parts, "default")
				}
				fields = append(fields, InfoField{Name: fmt.Sprintf("stream %d", i), Value: strings.Join(parts, " · ")})
			}
		}
		rows.Close()
	}
	writeJSON(w, http.StatusOK, FileInfo{Title: title, Fields: fields})
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
