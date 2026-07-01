package catalog

// "Моя волна" — personal infinite radio. The server picks ONE next track per
// request, scoring candidates by the user's listening affinity (artists/genres
// aggregated from listening_events), favorites, mood BPM fit and variety;
// completion feedback from the previous wave track steers the pick away from
// (skip) or towards (full listen) its artist/genre.

import (
	"encoding/json"
	"net/http"
)

type waveMood struct {
	lo, hi int     // hard BPM window (NULL bpm always allowed, with a small penalty)
	center float64 // soft target: score decays with distance from it
}

// Mood presets: спокойное / рабочее / драйв.
var waveMoods = map[string]waveMood{
	"calm":  {lo: 0, hi: 115, center: 82},
	"work":  {lo: 85, hi: 140, center: 112},
	"drive": {lo: 110, hi: 1000, center: 142},
}

type waveNextReq struct {
	Mood           string   `json:"mood"`
	LastTrackID    string   `json:"last_track_id"`
	LastCompletion float64  `json:"last_completion"` // 0..1 of the previous wave track
	Exclude        []string `json:"exclude"`         // already played in this wave session
}

func (s *Store) waveNext(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var req waveNextReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid json")
		return
	}
	mood, ok := waveMoods[req.Mood]
	if !ok {
		mood = waveMoods["work"]
	}
	if req.Exclude == nil {
		req.Exclude = []string{}
	}
	if len(req.Exclude) > 500 {
		req.Exclude = req.Exclude[len(req.Exclude)-500:]
	}

	// Skip → steer away from the last track's artist/genre; a full listen →
	// lean in; otherwise a mild same-artist penalty keeps the wave varied.
	artistShift, genreShift := -1.0, 0.0
	switch {
	case req.LastTrackID == "":
		artistShift, genreShift = 0, 0
	case req.LastCompletion < 0.4:
		artistShift, genreShift = -3.0, -1.5
	case req.LastCompletion >= 0.85:
		artistShift, genreShift = 0.75, 0.5
	}

	var lastID interface{}
	if req.LastTrackID != "" {
		lastID = req.LastTrackID
	}

	// First pass avoids anything heard in the last 12h; a small library can
	// exhaust that, so the fallback only blocks the last 15 minutes.
	track, err := s.pickWaveTrack(r, uid, mood, req, lastID, artistShift, genreShift, 12)
	if err == nil && track == nil {
		track, err = s.pickWaveTrack(r, uid, mood, req, lastID, artistShift, genreShift, 0.25)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"track": track})
}

func (s *Store) pickWaveTrack(
	r *http.Request, uid string, mood waveMood, req waveNextReq,
	lastID interface{}, artistShift, genreShift, noRepeatHours float64,
) (*Track, error) {
	// One statement: affinity CTEs over the last 180 days, then a scored pick.
	// random() jitter keeps consecutive waves from being identical.
	rows, err := s.pool.Query(r.Context(), `
		WITH last_track AS (
			SELECT artist_id, genre_id FROM tracks WHERE id = $6::uuid
		), art_aff AS (
			SELECT t.artist_id AS id,
			       ln(1 + count(*) + 2 * count(*) FILTER (WHERE le.completed))::float AS score
			FROM listening_events le JOIN tracks t ON t.id = le.track_id
			WHERE le.user_id = $1 AND le.started_at > now() - interval '180 days'
			  AND t.artist_id IS NOT NULL
			GROUP BY t.artist_id
		), gen_aff AS (
			SELECT t.genre_id AS id, ln(1 + count(*))::float AS score
			FROM listening_events le JOIN tracks t ON t.id = le.track_id
			WHERE le.user_id = $1 AND le.started_at > now() - interval '180 days'
			  AND t.genre_id IS NOT NULL
			GROUP BY t.genre_id
		), recent AS (
			SELECT DISTINCT track_id FROM listening_events
			WHERE user_id = $1 AND started_at > now() - ($9::float * interval '1 hour')
		)
		`+trackSelect+`
		LEFT JOIN art_aff aa ON aa.id = t.artist_id
		LEFT JOIN gen_aff ga ON ga.id = t.genre_id
		LEFT JOIN favorites f ON f.user_id = $1 AND f.track_id = t.id
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL
		  AND COALESCE(t.duration_seconds, 240) BETWEEN 60 AND 900
		  AND (t.bpm IS NULL OR t.bpm BETWEEN $2 AND $3)
		  AND NOT (t.id = ANY($5::uuid[]))
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.user_id = $1 AND d.track_id = t.id)
		  AND NOT EXISTS (SELECT 1 FROM recent rc WHERE rc.track_id = t.id)
		ORDER BY (
			COALESCE(aa.score, 0) * 1.5
			+ COALESCE(ga.score, 0)
			+ CASE WHEN f.track_id IS NOT NULL THEN 1.5 ELSE 0 END
			+ CASE WHEN t.bpm IS NULL THEN -0.5
			       ELSE -abs(t.bpm - $4)::float / 30.0 END
			+ CASE WHEN t.artist_id IS NOT NULL
			        AND t.artist_id = (SELECT artist_id FROM last_track) THEN $7::float ELSE 0 END
			+ CASE WHEN t.genre_id IS NOT NULL
			        AND t.genre_id = (SELECT genre_id FROM last_track) THEN $8::float ELSE 0 END
			+ random() * 2.5
		) DESC
		LIMIT 1`,
		uid, mood.lo, mood.hi, mood.center, req.Exclude, lastID, artistShift, genreShift, noRepeatHours)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tracks, err := scanTracks(rows)
	if err != nil {
		return nil, err
	}
	if len(tracks) == 0 {
		return nil, nil
	}
	return &tracks[0], nil
}
