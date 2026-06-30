-- Migrate legacy video data (movies/series/seasons/episodes + streams/chapters)
-- into the unified model (sections + video_container/video_item/...). Auto-creates
-- a section per legacy category, but only when such data exists — fresh installs
-- stay empty. Idempotent-ish: skipped if the items are already migrated (matched
-- by path). Legacy tables are kept for now and dropped in a later cleanup.
DO $$
DECLARE
	films uuid; ser uuid; web uuid; clips uuid;
BEGIN
	-- ── Films: plain movies ──
	IF EXISTS (SELECT 1 FROM movies WHERE is_web = false AND is_music_video = false) THEN
		INSERT INTO sections (name, domain, parser, display_type) VALUES ('Фильмы', 'video', 'movie', 'grid') RETURNING id INTO films;
		INSERT INTO video_item (section_id, path, size, mtime, hash_head, title, year, duration_seconds, description, poster_path, deleted_at, created_at)
			SELECT films, path, size, mtime, hash_head, title, year, duration_seconds, description, poster_path, deleted_at, created_at
			FROM movies m WHERE is_web = false AND is_music_video = false
			AND NOT EXISTS (SELECT 1 FROM video_item vi WHERE vi.path = m.path);
	END IF;

	-- ── Clips: music videos ──
	IF EXISTS (SELECT 1 FROM movies WHERE is_music_video = true) THEN
		INSERT INTO sections (name, domain, parser, display_type) VALUES ('Клипы', 'video', 'flat', 'tiles') RETURNING id INTO clips;
		INSERT INTO video_item (section_id, path, size, mtime, hash_head, title, year, duration_seconds, deleted_at, created_at)
			SELECT clips, path, size, mtime, hash_head, title, year, duration_seconds, deleted_at, created_at
			FROM movies m WHERE is_music_video = true
			AND NOT EXISTS (SELECT 1 FROM video_item vi WHERE vi.path = m.path);
	END IF;

	-- ── Web: channels ──
	IF EXISTS (SELECT 1 FROM movies WHERE is_web = true) THEN
		INSERT INTO sections (name, domain, parser, display_type) VALUES ('Web', 'video', 'channel', 'tiles') RETURNING id INTO web;
		INSERT INTO video_container (section_id, title, label)
			SELECT DISTINCT web, web_channel, 'channel' FROM movies WHERE is_web = true AND web_channel IS NOT NULL;
		INSERT INTO video_item (section_id, container_id, path, size, mtime, hash_head, title, duration_seconds, deleted_at, created_at)
			SELECT web, c.id, m.path, m.size, m.mtime, m.hash_head, m.title, m.duration_seconds, m.deleted_at, m.created_at
			FROM movies m JOIN video_container c ON c.section_id = web AND c.title = m.web_channel
			WHERE m.is_web = true
			AND NOT EXISTS (SELECT 1 FROM video_item vi WHERE vi.path = m.path);
	END IF;

	-- ── Series → series/season containers + episode items ──
	IF EXISTS (SELECT 1 FROM series) THEN
		INSERT INTO sections (name, domain, parser, display_type) VALUES ('Сериалы', 'video', 'series', 'grid') RETURNING id INTO ser;
		INSERT INTO video_container (section_id, title, label, level)
			SELECT ser, title, 'series', 0 FROM series;
		INSERT INTO video_container (section_id, parent_id, title, label, level, ordinal)
			SELECT ser, sc.id, 'Сезон ' || se.number, 'season', 1, se.number
			FROM seasons se JOIN series s ON s.id = se.series_id
			JOIN video_container sc ON sc.section_id = ser AND sc.parent_id IS NULL AND sc.title = s.title;
		INSERT INTO video_item (section_id, container_id, path, size, mtime, hash_head, title, ordinal, duration_seconds, description, deleted_at, created_at)
			SELECT ser, secc.id, e.path, e.size, e.mtime, e.hash_head, e.title, e.number, e.duration_seconds, e.description, e.deleted_at, e.created_at
			FROM episodes e JOIN seasons se ON se.id = e.season_id JOIN series s ON s.id = se.series_id
			JOIN video_container sc ON sc.section_id = ser AND sc.parent_id IS NULL AND sc.title = s.title
			JOIN video_container secc ON secc.section_id = ser AND secc.parent_id = sc.id AND secc.title = 'Сезон ' || se.number
			WHERE NOT EXISTS (SELECT 1 FROM video_item vi WHERE vi.path = e.path);
	END IF;

	-- ── Streams + chapters, mapped by path (movie/episode path = item path) ──
	INSERT INTO video_streams (item_id, kind, index, language, codec, is_default)
		SELECT vi.id, vt.kind, vt.index, vt.language, vt.codec, vt.is_default
		FROM video_tracks vt
		JOIN (SELECT id, path FROM movies UNION ALL SELECT id, path FROM episodes) src ON src.id = vt.media_id
		JOIN video_item vi ON vi.path = src.path
		ON CONFLICT (item_id, kind, index) DO NOTHING;
	INSERT INTO video_item_chapters (item_id, index, start_seconds, end_seconds, title)
		SELECT vi.id, vc.index, vc.start_seconds, vc.end_seconds, vc.title
		FROM video_chapters vc
		JOIN (SELECT id, path FROM movies UNION ALL SELECT id, path FROM episodes) src ON src.id = vc.media_id
		JOIN video_item vi ON vi.path = src.path
		ON CONFLICT (item_id, index) DO NOTHING;
END $$;
