package catalog

// "Моя волна" — personal infinite radio. The server picks ONE next track per
// request, scoring candidates by the user's listening affinity (artists/genres
// aggregated from listening_events), favorites, mood BPM fit and variety;
// completion feedback from the previous wave track steers the pick away from
// (skip) or towards (full listen) its artist/genre.

import (
	"encoding/json"
	"math/rand"
	"net/http"
	"regexp"
)

var uuidLikeRe = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

type waveMood struct {
	lo, hi int     // hard BPM window (NULL bpm always allowed, with a small penalty)
	center float64 // soft target: score decays with distance from it
	dc     float64 // danceability target (Essentia ~0..3); NULL descriptor = neutral
	// Жанровая окраска (ILIKE-паттерны по имени жанра): работает сразу, ещё
	// ДО анализа BPM/дескрипторов — иначе на свежей библиотеке все настроения
	// звучали одинаково (BPM NULL пропускает окно, остальное нейтрально).
	boost, avoid []string
}

// Mood presets. BPM windows overlap on purpose — the center steers the feel,
// the window only cuts obvious outliers. dc adds a second, timbre-aware axis so
// moods aren't BPM-only once Essentia descriptors are available.
// Паттерны выверены по реальному словарю жанров (яндексовые слаги: rusrock,
// estrada, phonkgenre, vgm, naturesounds…) — не по абстрактным англоязычным
// тегам. %hard% сознательно широкий: hardcore + hard rock + hardrock.
var waveMoods = map[string]waveMood{
	"relax": {lo: 0, hi: 95, center: 68, dc: 0.7, // сон, чтение, фон без ритма
		boost: []string{"%ambient%", "%classical%", "%instrumental%", "%jazz%", "%lounge%", "%meditat%", "%relax%", "%nature%", "%new age%", "%newage%", "%downtempo%", "%soundtrack%", "%score%", "%piano%"},
		avoid: []string{"%metal%", "%punk%", "%hard%", "%drum%", "%dnb%", "%dance%", "%techno%", "%rap%", "%hip%", "%edm%", "%step%", "%phonk%", "%trance%", "%podcast%"}},
	"calm": {lo: 0, hi: 115, center: 82, dc: 0.9, // спокойное
		boost: []string{"%indie%", "%folk%", "%soul%", "%blues%", "%jazz%", "%downtempo%", "%bard%", "%country%", "%gospel%", "%celtic%", "%estrada%", "%vocal%"},
		avoid: []string{"%metal%", "%hard%", "%techno%", "%punk%", "%edm%", "%dnb%", "%drum%", "%phonk%", "%step%", "%podcast%"}},
	"work": {lo: 85, hi: 140, center: 112, dc: 1.1, // рабочее — ровный фон
		boost: []string{"%electro%", "%synth%", "%indie%", "%instrumental%", "%house%", "%idm%", "%triphop%", "%newwave%", "%soundtrack%", "%score%", "%vgm%", "%videogame%", "%downtempo%"},
		avoid: []string{"%meditat%", "%nature%", "%hardcor%", "%deathmetal%", "%death metal%", "%blackmetal%", "%extrememetal%", "%fairytal%", "%children%", "%podcast%"}},
	"party": {lo: 95, hi: 135, center: 122, dc: 1.5, // танцевальный пульс
		boost: []string{"%dance%", "%disco%", "%house%", "%pop%", "%funk%", "%edm%", "%electro%", "%rnb%", "%reggaeton%", "%ska%"},
		avoid: []string{"%ambient%", "%classical%", "%folk%", "%meditat%", "%nature%", "%relax%", "%bard%", "%shanson%", "%fairytal%", "%children%", "%podcast%"}},
	"drive": {lo: 110, hi: 1000, center: 142, dc: 1.3,
		boost: []string{"%rock%", "%metal%", "%punk%", "%alternative%", "%industrial%", "%rnr%", "%grunge%"},
		avoid: []string{"%ambient%", "%classical%", "%jazz%", "%meditat%", "%nature%", "%relax%", "%lounge%", "%estrada%", "%bard%", "%shanson%", "%newage%", "%new age%", "%fairytal%", "%children%", "%podcast%"}},
	"sport": {lo: 125, hi: 1000, center: 165, dc: 1.4, // бег/тренировка
		boost: []string{"%edm%", "%trance%", "%techno%", "%dnb%", "%drum%", "%neurofunk%", "%liquid%", "%electro%", "%hip%", "%rap%", "%phonk%", "%breakbeat%", "%step%", "%bass%", "%halftime%", "%garage%"},
		avoid: []string{"%ambient%", "%classical%", "%jazz%", "%folk%", "%meditat%", "%nature%", "%relax%", "%lounge%", "%bard%", "%shanson%", "%estrada%", "%newage%", "%new age%", "%fairytal%", "%children%", "%podcast%"}},
}

type waveNextReq struct {
	Mood           string   `json:"mood"`
	SeedTrackID    string   `json:"seed_track_id"` // non-empty → track-seeded wave (similar-to-this)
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
	if req.SeedTrackID != "" && !uuidLikeRe.MatchString(req.SeedTrackID) {
		req.SeedTrackID = ""
	}
	// LastTrackID и Exclude идут в SQL как ::uuid / ::uuid[] — один не-UUID
	// от клиента давал 500 на КАЖДЫЙ запрос волны до конца сессии (exclude
	// копится на клиенте). Чистим: невалидное — прочь.
	if req.LastTrackID != "" && !uuidLikeRe.MatchString(req.LastTrackID) {
		req.LastTrackID = ""
	}
	if len(req.Exclude) > 0 {
		valid := req.Exclude[:0]
		for _, id := range req.Exclude {
			if uuidLikeRe.MatchString(id) {
				valid = append(valid, id)
			}
		}
		req.Exclude = valid
	}
	if len(req.Exclude) > 500 {
		req.Exclude = req.Exclude[len(req.Exclude)-500:]
	}

	// Связность радио: по умолчанию МЕНЯЕМ артиста (−1.0), но ДЕРЖИМ жанр
	// предыдущего трека (+1.2) — так волна идёт связными блоками одного вайба,
	// не зацикливаясь на артисте. Скип → уходим и от артиста, и от жанра
	// (не зашло). Полное прослушивание → держим жанр крепче.
	artistShift, genreShift := -1.0, 1.2
	switch {
	case req.LastTrackID == "":
		artistShift, genreShift = 0, 0
	case req.LastCompletion < 0.4:
		artistShift, genreShift = -3.0, -1.0
	case req.LastCompletion >= 0.85:
		artistShift, genreShift = 0.5, 1.8
	}

	var lastID interface{}
	if req.LastTrackID != "" {
		lastID = req.LastTrackID
	}

	// First pass avoids anything heard in the last 12h; a small library can
	// exhaust that, so the fallback only blocks the last 15 minutes.
	pick := func(noRepeatHours float64) (*Track, error) {
		if req.SeedTrackID != "" {
			return s.pickSeededTrack(r, uid, req, lastID, artistShift, genreShift, noRepeatHours)
		}
		return s.pickWaveTrack(r, uid, mood, req, lastID, artistShift, genreShift, noRepeatHours)
	}
	track, err := pick(12)
	if err == nil && track == nil {
		track, err = pick(0.25)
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
	// Variety window: artists of the last few wave picks get a repeat penalty.
	lastFew := req.Exclude
	if len(lastFew) > 5 {
		lastFew = lastFew[len(lastFew)-5:]
	}

	// One statement, several affinity sources — this is what makes the wave
	// usable from a cold start:
	//   listened  — plays over 180 days (completed listens count double);
	//   curated   — favorites + the user's OWN playlists: explicit taste that
	//               exists before any listening history does;
	//   pop       — global 90-day popularity across all users, a weak prior
	//               that carries a brand-new user until signals accumulate;
	//   dec_aff   — preferred decades (an 80s-rock listener stays in era);
	//   bad_art   — artists the user keeps disliking are demoted early.
	//
	// Affinities are NORMALIZED to 0..1 (divided by the user's max) before
	// weighting. Raw ln-scores made the gap between the #1 artist and the tail
	// ~5-6 points — beyond any jitter or repeat penalty — so the wave orbited
	// the same 2-3 artists of one genre. Normalized terms keep the ORDER of
	// preferences but bound the gap, letting variety pressure actually work:
	//   sess_art      — artist fatigue over the whole wave session;
	//   recent_genres — genre fatigue over the last few picks.
	// The final pick is a weighted draw among the top candidates (see below),
	// not a hard argmax.
	rows, err := s.pool.Query(r.Context(), `
		WITH last_track AS (
			SELECT artist_id, genre_id, bpm, music_key, music_scale FROM tracks WHERE id = $6::uuid
		), ev AS (
			SELECT t.artist_id, t.genre_id, t.year, le.completed
			FROM listening_events le JOIN tracks t ON t.id = le.track_id
			WHERE le.user_id = $1 AND le.started_at > now() - interval '180 days'
		), curated AS (
			SELECT t.artist_id, t.genre_id, t.year
			FROM (
				SELECT track_id FROM favorites WHERE user_id = $1
				UNION ALL
				SELECT pt.track_id FROM playlist_tracks pt
				JOIN playlists p ON p.id = pt.playlist_id AND p.owner_id = $1 AND p.is_smart = false
				UNION ALL
				-- лайкнутые плейлисты: явный вкус, даже если плейлист чужой
				SELECT pt.track_id FROM playlist_likes pl
				JOIN playlist_tracks pt ON pt.playlist_id = pl.playlist_id
				WHERE pl.user_id = $1
			) x JOIN tracks t ON t.id = x.track_id
		), art_aff AS (
			SELECT id, ln(1 + sum(w))::float AS score FROM (
				SELECT artist_id AS id, 1 + CASE WHEN completed THEN 2 ELSE 0 END AS w
				FROM ev WHERE artist_id IS NOT NULL
				UNION ALL
				SELECT artist_id, 2 FROM curated WHERE artist_id IS NOT NULL
			) u GROUP BY id
		), gen_aff AS (
			SELECT id, ln(1 + sum(w))::float AS score FROM (
				SELECT genre_id AS id, 1 AS w FROM ev WHERE genre_id IS NOT NULL
				UNION ALL
				SELECT genre_id, 2 FROM curated WHERE genre_id IS NOT NULL
			) u GROUP BY id
		), dec_aff AS (
			SELECT dec, ln(1 + count(*))::float AS score FROM (
				SELECT (year/10)*10 AS dec FROM ev WHERE year IS NOT NULL AND year > 1900
				UNION ALL
				SELECT (year/10)*10 FROM curated WHERE year IS NOT NULL AND year > 1900
			) u GROUP BY dec
		), pop AS (
			SELECT track_id AS id, ln(1 + count(*))::float AS score
			FROM listening_events
			WHERE started_at > now() - interval '90 days'
			GROUP BY track_id
		), bad_art AS (
			SELECT t.artist_id AS id, ln(1 + count(*))::float AS score
			FROM dislikes d JOIN tracks t ON t.id = d.track_id
			WHERE d.user_id = $1 AND t.artist_id IS NOT NULL
			GROUP BY t.artist_id
		), recent_artists AS (
			SELECT DISTINCT artist_id FROM tracks
			WHERE id = ANY($10::uuid[]) AND artist_id IS NOT NULL
		), sess_art AS (
			SELECT artist_id AS id, count(*) AS n FROM tracks
			WHERE id = ANY($5::uuid[]) AND artist_id IS NOT NULL GROUP BY artist_id
		), recent_genres AS (
			SELECT t2.genre_id AS id, count(*) AS n FROM tracks t2
			WHERE t2.id = ANY($10::uuid[]) AND t2.genre_id IS NOT NULL GROUP BY t2.genre_id
		), art_max AS (SELECT COALESCE(max(score), 0) AS m FROM art_aff
		), gen_max AS (SELECT COALESCE(max(score), 0) AS m FROM gen_aff
		), dec_max AS (SELECT COALESCE(max(score), 0) AS m FROM dec_aff
		), pop_max AS (SELECT COALESCE(max(score), 0) AS m FROM pop
		), bad_max AS (SELECT COALESCE(max(score), 0) AS m FROM bad_art
		), recent AS (
			SELECT DISTINCT track_id FROM listening_events
			WHERE user_id = $1 AND started_at > now() - ($9::float * interval '1 hour')
		)
		`+trackSelect+`
		LEFT JOIN art_aff aa ON aa.id = t.artist_id
		LEFT JOIN gen_aff ga ON ga.id = t.genre_id
		LEFT JOIN dec_aff da ON t.year IS NOT NULL AND da.dec = (t.year/10)*10
		LEFT JOIN pop pp ON pp.id = t.id
		LEFT JOIN bad_art ba ON ba.id = t.artist_id
		LEFT JOIN sess_art sa ON sa.id = t.artist_id
		LEFT JOIN recent_genres rg ON rg.id = t.genre_id
		LEFT JOIN genres wg ON wg.id = t.genre_id
		LEFT JOIN favorites f ON f.user_id = $1 AND f.track_id = t.id
		CROSS JOIN art_max am CROSS JOIN gen_max gm CROSS JOIN dec_max dm
		CROSS JOIN pop_max pm CROSS JOIN bad_max bm
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL
		  AND COALESCE(t.duration_seconds, 240) BETWEEN 60 AND 900
		  AND (t.bpm IS NULL OR t.bpm BETWEEN $2 AND $3)
		  AND NOT (t.id = ANY($5::uuid[]))
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.user_id = $1 AND d.track_id = t.id)
		  AND NOT EXISTS (SELECT 1 FROM recent rc WHERE rc.track_id = t.id)
		ORDER BY (
			COALESCE(aa.score / NULLIF(am.m, 0), 0) * 3.0
			+ COALESCE(ga.score / NULLIF(gm.m, 0), 0) * 2.2
			+ COALESCE(da.score / NULLIF(dm.m, 0), 0) * 0.8
			+ COALESCE(pp.score / NULLIF(pm.m, 0), 0) * 0.8
			- COALESCE(ba.score / NULLIF(bm.m, 0), 0) * 1.5
			+ CASE WHEN f.track_id IS NOT NULL THEN 0.35 ELSE 0 END
			-- Настроение: окно [lo,hi] уже гарантирует общий диапазон, поэтому
			-- тяга к центру мягкая…
			+ CASE WHEN t.bpm IS NULL THEN -0.5
			       ELSE -abs(t.bpm - $4)::float / 40.0 END
			-- …а гладкость темпа даёт связность с BPM предыдущего трека:
			-- энергичный не сменится спокойным рывком.
			+ CASE WHEN t.bpm IS NOT NULL AND (SELECT bpm FROM last_track) IS NOT NULL
			       THEN -abs(t.bpm - (SELECT bpm FROM last_track))::float / 45.0 ELSE 0 END
			-- Танцевальность (Essentia): второй ориентир настроения, если есть.
			+ CASE WHEN t.danceability IS NULL THEN 0
			       ELSE -abs(t.danceability - $11::float) / 1.5 END
			-- Жанровая окраска настроения: главный различитель, пока BPM и
			-- дескрипторы ещё не посчитаны (и полезный сигнал после).
			+ CASE WHEN wg.name ILIKE ANY($12::text[]) THEN 1.4 ELSE 0 END
			- CASE WHEN wg.name ILIKE ANY($13::text[]) THEN 1.8 ELSE 0 END
			-- Гармоничный переход: та же тоника, что у прошлого трака, звучит
			-- слитно (та же лад-пара — сильнее, параллельная — слабее).
			+ CASE WHEN t.music_key IS NOT NULL AND (SELECT music_key FROM last_track) IS NOT NULL
			        AND t.music_key = (SELECT music_key FROM last_track)
			       THEN CASE WHEN t.music_scale IS NOT DISTINCT FROM (SELECT music_scale FROM last_track)
			                 THEN 0.4 ELSE 0.2 END
			       ELSE 0 END
			+ CASE WHEN t.artist_id IN (SELECT artist_id FROM recent_artists) THEN -2.0 ELSE 0 END
			- COALESCE(ln(1 + sa.n), 0) * 1.2
			- COALESCE(rg.n, 0) * 0.3
			+ CASE WHEN t.artist_id IS NOT NULL
			        AND t.artist_id = (SELECT artist_id FROM last_track) THEN $7::float ELSE 0 END
			+ CASE WHEN t.genre_id IS NOT NULL
			        AND t.genre_id = (SELECT genre_id FROM last_track) THEN $8::float ELSE 0 END
			+ random() * 0.5
		) DESC
		LIMIT 12`,
		uid, mood.lo, mood.hi, mood.center, req.Exclude, lastID, artistShift, genreShift,
		noRepeatHours, lastFew, mood.dc, mood.boost, mood.avoid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tracks, err := scanTracks(rows)
	if err != nil {
		return nil, err
	}
	return drawWeighted(tracks), nil
}

// drawWeighted picks among the top candidates instead of a hard argmax: rank i
// gets weight 0.72^i (top pick ~29%, #2 ~21%, …). Even when affinity gaps are
// large, the wave keeps sampling beyond the single best row — this is the main
// anti-looping lever alongside the fatigue penalties.
func drawWeighted(tracks []Track) *Track {
	if len(tracks) == 0 {
		return nil
	}
	total, w := 0.0, 1.0
	weights := make([]float64, len(tracks))
	for i := range tracks {
		weights[i] = w
		total += w
		w *= 0.72
	}
	pick := rand.Float64() * total
	for i := range tracks {
		if pick < weights[i] {
			return &tracks[i]
		}
		pick -= weights[i]
	}
	return &tracks[len(tracks)-1]
}

// pickSeededTrack scores candidates by SIMILARITY TO ONE TRACK instead of the
// user's overall taste — «волна по треку». Weights differ from the regular
// wave on purpose:
//   - the seed's GENRE is the strongest signal (+2.5);
//   - artists similar to the seed's artist (the Deezer artist_similar cache)
//     rank high (+1.8);
//   - the seed's OWN artist gets a deliberately moderate +1.2 — enough to
//     appear, not enough to turn the wave into "this artist's discography";
//   - closeness of BPM (to the seed's, not to a mood center) and of decade;
//   - the user's normalized taste still whispers (×0.8 / ×0.5), dislikes and
//     variety/fatigue penalties work exactly like in the regular wave.
func (s *Store) pickSeededTrack(
	r *http.Request, uid string, req waveNextReq,
	lastID interface{}, artistShift, genreShift, noRepeatHours float64,
) (*Track, error) {
	lastFew := req.Exclude
	if len(lastFew) > 5 {
		lastFew = lastFew[len(lastFew)-5:]
	}
	// «Похоже по звучанию» (MusiCNN-эмбеддинги): топ соседей seed'а из
	// in-memory индекса подмешивается в SQL-скоринг. Пустой набор (ML не
	// включён / трек не проанализирован) — нейтрален.
	embIDs, embScores := []string{}, []float32{}
	for _, h := range s.similarByEmbedding(r.Context(), req.SeedTrackID, 200) {
		embIDs = append(embIDs, h.ID)
		embScores = append(embScores, h.Score)
	}
	rows, err := s.pool.Query(r.Context(), `
		WITH seed AS (
			SELECT artist_id, genre_id, year, bpm, danceability, music_key, music_scale
			FROM tracks WHERE id = $2::uuid
		), emb_sim AS (
			SELECT id, score FROM unnest($9::uuid[], $10::float4[]) AS e(id, score)
		), seed_sim AS (
			SELECT similar_id AS id FROM artist_similar
			WHERE artist_id = (SELECT artist_id FROM seed)
		), last_track AS (
			SELECT artist_id, genre_id FROM tracks WHERE id = $6::uuid
		), ev AS (
			SELECT t.artist_id, t.genre_id FROM listening_events le
			JOIN tracks t ON t.id = le.track_id
			WHERE le.user_id = $1 AND le.started_at > now() - interval '180 days'
		), art_aff AS (
			SELECT artist_id AS id, ln(1 + count(*))::float AS score FROM ev
			WHERE artist_id IS NOT NULL GROUP BY artist_id
		), gen_aff AS (
			SELECT genre_id AS id, ln(1 + count(*))::float AS score FROM ev
			WHERE genre_id IS NOT NULL GROUP BY genre_id
		), art_max AS (SELECT COALESCE(max(score), 0) AS m FROM art_aff
		), gen_max AS (SELECT COALESCE(max(score), 0) AS m FROM gen_aff
		), bad_art AS (
			SELECT t.artist_id AS id, ln(1 + count(*))::float AS score
			FROM dislikes d JOIN tracks t ON t.id = d.track_id
			WHERE d.user_id = $1 AND t.artist_id IS NOT NULL
			GROUP BY t.artist_id
		), bad_max AS (SELECT COALESCE(max(score), 0) AS m FROM bad_art
		), recent_artists AS (
			SELECT DISTINCT artist_id FROM tracks
			WHERE id = ANY($7::uuid[]) AND artist_id IS NOT NULL
		), sess_art AS (
			SELECT artist_id AS id, count(*) AS n FROM tracks
			WHERE id = ANY($3::uuid[]) AND artist_id IS NOT NULL GROUP BY artist_id
		), recent_genres AS (
			SELECT t2.genre_id AS id, count(*) AS n FROM tracks t2
			WHERE t2.id = ANY($7::uuid[]) AND t2.genre_id IS NOT NULL GROUP BY t2.genre_id
		), recent AS (
			SELECT DISTINCT track_id FROM listening_events
			WHERE user_id = $1 AND started_at > now() - ($8::float * interval '1 hour')
		)
		`+trackSelect+`
		LEFT JOIN art_aff aa ON aa.id = t.artist_id
		LEFT JOIN gen_aff ga ON ga.id = t.genre_id
		LEFT JOIN bad_art ba ON ba.id = t.artist_id
		LEFT JOIN sess_art sa ON sa.id = t.artist_id
		LEFT JOIN recent_genres rg ON rg.id = t.genre_id
		LEFT JOIN favorites f ON f.user_id = $1 AND f.track_id = t.id
		LEFT JOIN emb_sim es ON es.id = t.id
		CROSS JOIN art_max am CROSS JOIN gen_max gm CROSS JOIN bad_max bm
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL
		  AND t.id <> $2::uuid
		  AND COALESCE(t.duration_seconds, 240) BETWEEN 60 AND 900
		  AND NOT (t.id = ANY($3::uuid[]))
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.user_id = $1 AND d.track_id = t.id)
		  AND NOT EXISTS (SELECT 1 FROM recent rc WHERE rc.track_id = t.id)
		ORDER BY (
			CASE WHEN t.genre_id IS NOT NULL AND t.genre_id = (SELECT genre_id FROM seed) THEN 2.5 ELSE 0 END
			+ CASE WHEN t.artist_id IN (SELECT id FROM seed_sim) THEN 1.8 ELSE 0 END
			+ CASE WHEN t.artist_id IS NOT NULL AND t.artist_id = (SELECT artist_id FROM seed) THEN 1.2 ELSE 0 END
			+ CASE WHEN t.year IS NOT NULL AND (SELECT year FROM seed) IS NOT NULL
			       THEN 0.8 * (1 - LEAST(abs(t.year - (SELECT year FROM seed)), 20)::float / 20.0) ELSE 0 END
			+ CASE WHEN t.bpm IS NULL OR (SELECT bpm FROM seed) IS NULL THEN -0.2
			       ELSE -abs(t.bpm - (SELECT bpm FROM seed))::float / 40.0 END
			-- Танцевальность как у seed — «похожесть по ощущению», не только темп.
			+ CASE WHEN t.danceability IS NULL OR (SELECT danceability FROM seed) IS NULL THEN 0
			       ELSE -abs(t.danceability - (SELECT danceability FROM seed)) / 1.5 END
			-- Общая тоника с seed — гармонически близкий кандидат.
			+ CASE WHEN t.music_key IS NOT NULL AND (SELECT music_key FROM seed) IS NOT NULL
			        AND t.music_key = (SELECT music_key FROM seed)
			       THEN CASE WHEN t.music_scale IS NOT DISTINCT FROM (SELECT music_scale FROM seed)
			                 THEN 0.4 ELSE 0.2 END
			       ELSE 0 END
			-- ML: косинусная близость по звучанию (0..1) — сильный сигнал.
			+ COALESCE(es.score, 0) * 2.0
			+ COALESCE(aa.score / NULLIF(am.m, 0), 0) * 0.8
			+ COALESCE(ga.score / NULLIF(gm.m, 0), 0) * 0.5
			+ CASE WHEN f.track_id IS NOT NULL THEN 0.3 ELSE 0 END
			- COALESCE(ba.score / NULLIF(bm.m, 0), 0) * 1.5
			- COALESCE(ln(1 + sa.n), 0) * 1.2
			- COALESCE(rg.n, 0) * 0.3
			+ CASE WHEN t.artist_id IN (SELECT artist_id FROM recent_artists) THEN -2.0 ELSE 0 END
			+ CASE WHEN t.artist_id IS NOT NULL
			        AND t.artist_id = (SELECT artist_id FROM last_track) THEN $4::float ELSE 0 END
			+ CASE WHEN t.genre_id IS NOT NULL
			        AND t.genre_id = (SELECT genre_id FROM last_track) THEN $5::float ELSE 0 END
			+ random() * 0.5
		) DESC
		LIMIT 12`,
		uid, req.SeedTrackID, req.Exclude, artistShift, genreShift, lastID, lastFew, noRepeatHours,
		embIDs, embScores)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tracks, err := scanTracks(rows)
	if err != nil {
		return nil, err
	}
	return drawWeighted(tracks), nil
}
