# Этап 01: База данных

## Цель

Спроектировать и реализовать полную схему БД, систему миграций, индексы (включая FTS) и подключение из приложения. На выходе — `readyz` проверяет реальное соединение с БД, схема развёрнута.

## Предусловия

- Этап 00 завершён.

## Релевантные разделы SPEC

- §4 — Структура медиа и сканер (поля для треков, альбомов и т.д.)
- §5 — Метаданные (BPM, теги, обложки)
- §7 — Авторизация (users, sessions, invites)
- §9.2 — Поиск (PG FTS, `pg_trgm`)
- §13 — История прослушиваний (`listening_events`, партиционирование)
- §14.2 — Smart-плейлисты (правила в JSONB)
- §16 — Видео: серии, фильмы, эпизоды
- §19 — PostgreSQL настройки (индексы, пул)
- §21 — Принятые решения

## Задачи

### 1. Подключение к БД

- [ ] `pgx` + `pgxpool`, параметры пула из env (`DB_POOL_MAX_CONNS` и др.).
- [ ] `internal/db/db.go`: инициализация пула, ping при старте.
- [ ] `/readyz` теперь реально проверяет `db.Ping(ctx)` с таймаутом ~1 сек.

### 2. Система миграций

- [ ] `golang-migrate` (или `goose`), миграции в `migrations/`.
- [ ] Имена: `NNNN_description.up.sql` / `NNNN_description.down.sql`.
- [ ] Миграции применяются автоматически на старте сервиса.
- [ ] Команда `make migrate-up` / `make migrate-down` для ручного запуска.

### 3. Схема — пользователи и авторизация

- [ ] `users`: `id` (UUID), `username` (UNIQUE), `password_hash` (bcrypt), `role` (`admin`/`user`), `created_at`, `is_active`, `lastfm_token` (зашифровано).
- [ ] `sessions`: `id` (token), `user_id` (FK), `expires_at`, `created_at`, `last_seen_at`, `user_agent`, `ip`.
- [ ] `invites`: `id`, `code` (UNIQUE), `created_by` (FK users), `created_at`, `expires_at` (создаётся как `now() + interval '2 days'`), `used_by` (nullable FK users), `used_at`.
- [ ] `user_settings`: `user_id` (PK FK), `theme`, `audio_lang_priority` (array text), `equalizer_profile` (JSONB), `playback_mode` (`gapless`/`crossfade`/`normal`), `crossfade_seconds`, `volume_extended` (JSONB — конфиг расширенной шкалы).

### 4. Схема — аудио

- [ ] `artists`: `id`, `name`, `sort_name`, `bio`, `external_ids` (JSONB: MusicBrainz и т.п.).
- [ ] `albums`: `id`, `title`, `artist_id` (FK, nullable для compilation), `year`, `genre_id` (FK), `cover_path`, `external_ids` (JSONB).
- [ ] `tracks`: `id`, `path` (UNIQUE), `size`, `mtime`, `hash_head` (sha256 первого ~1 МБ), `title`, `artist_id`, `album_id`, `track_no`, `disc_no`, `year`, `genre_id`, `duration_seconds`, `bitrate`, `format`, `bpm` (nullable), `replaygain_track`, `replaygain_album`, `lyrics`, `deleted_at`, `created_at`, `updated_at`, `bpm_analyzed_at`.
- [ ] `genres`: `id`, `name` (UNIQUE).

### 5. Схема — видео

- [ ] `movies`: `id`, `path` (UNIQUE), `size`, `mtime`, `hash_head`, `title`, `year`, `genre_id`, `duration_seconds`, `description`, `poster_path`, `external_ids` (JSONB), `deleted_at`, `created_at`, `updated_at`.
- [ ] `series`: `id`, `title` (UNIQUE по каталогу), `description`, `poster_path`, `external_ids`, `created_at`.
- [ ] `seasons`: `id`, `series_id` (FK), `number`, `description`, `poster_path`.
- [ ] `episodes`: `id`, `season_id` (FK), `number`, `path` (UNIQUE), `size`, `mtime`, `hash_head`, `title`, `duration_seconds`, `description`, `thumbnail_path`, `deleted_at`, `created_at`, `updated_at`.
- [ ] `video_tracks`: `id`, `media_type` (`movie`/`episode`), `media_id`, `kind` (`audio`/`subtitle`), `index`, `language`, `codec`, `is_default`.
- [ ] `video_chapters`: `id`, `media_type`, `media_id`, `index`, `start_seconds`, `end_seconds`, `title` (опционально, не используется в UI, но хранится). _Используется только для функции «следующая/предыдущая глава»._

### 6. Схема — пользовательский контент

- [ ] `favorites`: `user_id`, `track_id`, `created_at` (составной PK).
- [ ] `dislikes`: `user_id`, `track_id`, `created_at` (составной PK). _Глобальный фильтр в каталоге опирается на эту таблицу._
- [ ] `playlists`: `id`, `owner_id` (FK), `name`, `cover_path`, `position`, `is_smart` (BOOL), `created_at`, `updated_at`.
- [ ] `playlist_tracks`: `playlist_id`, `track_id`, `position` (составной PK).
- [ ] `smart_playlists`: `playlist_id` (PK FK playlists, where is_smart=true), `rules` (JSONB), `sort`, `limit_count`.
- [ ] `watched_episodes`: `user_id`, `episode_id`, `watched_at`, `position_seconds` (составной PK).
- [ ] `resume_positions`: для аудио — `user_id`, текущая очередь, индекс активного трека, позиция; хранится как `(user_id PK, queue JSONB, active_index INT, position_seconds INT, updated_at)`.

### 7. Схема — история прослушиваний

- [ ] `listening_events`: `id`, `user_id`, `track_id`, `started_at`, `played_seconds`, `completed` (bool), `context_type` (`playlist`/`album`/`artist`/`shuffle`/`search`/`smart`/`recommend`), `context_id`.
- [ ] **Партиционирование по `started_at`** (помесячно через `pg_partman` или вручную). Документация по добавлению новых партиций — в `docs/db-maintenance.md`.

### 8. Схема — сканер

- [ ] `scan_state`: `id` (singleton row), `current_root`, `last_full_scan_at`, `last_incremental_scan_at`, `progress_percent`, `is_running`.
- [ ] `failed_files`: `id`, `path`, `media_type`, `error`, `attempted_at`, `attempts`.
- [ ] `external_api_cache`: `id`, `source` (musicbrainz/tmdb/...), `query_hash`, `response` (JSONB), `fetched_at`, `expires_at`.

### 9. Индексы

- [ ] B-tree: `tracks(path)` UNIQUE, `tracks(hash_head)`, `tracks(artist_id, album_id, track_no)`, `tracks(mtime)`.
- [ ] B-tree: `episodes(path)` UNIQUE, `episodes(season_id, number)`.
- [ ] B-tree: `listening_events(user_id, started_at DESC)`, `listening_events(track_id)`.
- [ ] B-tree: `sessions(expires_at)`, `invites(code)` UNIQUE, `invites(expires_at)`.
- [ ] **GIN** на FTS-колонки (см. §10).
- [ ] **GIN** на `tracks(genres)` если жанры массивом; иначе индекс на FK.

### 10. Full-Text Search

- [ ] Колонки `tracks.search_tsv`, `albums.search_tsv`, `artists.search_tsv`, `movies.search_tsv`, `series.search_tsv`, `episodes.search_tsv` — генерируемые `tsvector` через триггер или `GENERATED ALWAYS AS`.
- [ ] Конфигурация: `russian` + fallback на `simple`.
- [ ] **GIN-индексы** на каждой `search_tsv`.
- [ ] Опционально (рекомендуется): расширение `pg_trgm` для fuzzy-поиска по `artists.name`, `albums.title`, `tracks.title`.

### 11. PostgreSQL-настройки

- [ ] Документировать в `docs/db-tuning.md` рекомендуемые значения `shared_buffers`, `work_mem`, `effective_cache_size`, `wal_buffers`, `random_page_cost` (для SSD).
- [ ] Эти значения передаются в контейнер PostgreSQL через `postgresql.conf` или env переменные.

### 12. Тесты

- [ ] Unit-тесты на функции работы с БД (CRUD пользователей, инвайтов).
- [ ] Integration-тесты в `dockertest` или `testcontainers-go` против реальной PostgreSQL в подман-контейнере.

## Критерии приёмки

- [ ] Миграции применяются с чистой БД без ошибок.
- [ ] `/readyz` возвращает 503 при остановленной БД и 200 при доступной.
- [ ] Все таблицы из задач созданы и индексы добавлены.
- [ ] `pg_partman` (или вручную) создаёт партиции `listening_events` на текущий и следующий месяц.
- [ ] FTS-запрос `SELECT id FROM tracks WHERE search_tsv @@ plainto_tsquery('russian', 'тест')` работает.
- [ ] `docs/db-schema.md` содержит описание всех таблиц и связей (можно автогенерить через `pg_dump --schema-only`).
