# Схема базы данных

> **Документ устарел.** Он описывает только ранние миграции (примерно до `000009`) и с тех пор не обновлялся: с тех пор схема заметно изменилась — единая модель видео `video_item`/`video_container` (миграции `000029`/`000031`), разделы `sections`/`section_dirs`, эмбеддинги `track_embeddings` (`000055`) и др. Приведённые ниже таблицы, колонки и индексы могут расходиться с фактической схемой.
>
> Источник истины — каталог `migrations/`. Актуальный перечень таблиц с владельцами и миграциями — секция `tables` в `docs/map/server.json`.

## Расширения

- **pg_trgm** — поддержка fuzzy-поиска через оператор `%` и GIST-индексы по trigram.

## Таблицы

### Пользователи и авторизация

#### `users`

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Идентификатор пользователя |
| username | TEXT UNIQUE | Логин |
| password_hash | TEXT | bcrypt-хэш пароля |
| role | TEXT CHECK ('admin','user') | Роль |
| is_active | BOOLEAN | Активна ли учётка |
| lastfm_token | BYTEA | Зашифрованный токен Last.fm |
| created_at | TIMESTAMPTZ | Время создания |
| updated_at | TIMESTAMPTZ | Последнее обновление |

#### `sessions`

| Колонка | Тип | Описание |
|---|---|---|
| id | CHAR(64) PK | Токен сессии |
| user_id | UUID FK → users(id) | Владелец сессии |
| expires_at | TIMESTAMPTZ | Срок действия |
| created_at | TIMESTAMPTZ | Создана в |
| last_seen_at | TIMESTAMPTZ | Последняя активность |
| user_agent | TEXT | Браузер клиента |
| ip | INET | IP-адрес |

**Индексы:** `idx_sessions_expires` на `(expires_at)` для очистки истёкших; `idx_sessions_user` на `(user_id)`.

#### `invites`

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Идентификатор приглашения |
| code | TEXT UNIQUE | Код приглашения (одноразовый) |
| created_by | UUID FK → users(id) | Кто создал |
| created_at | TIMESTAMPTZ | Время создания |
| expires_at | TIMESTAMPTZ | TTL = 2 суток по умолчанию |
| used_by | UUID FK → users(id) | Кем использован |
| used_at | TIMESTAMPTZ | Время использования |

**Индексы:** `idx_invites_code` UNIQUE; `idx_invites_expires` для поиска просроченных.

#### `user_settings`

| Колонка | Тип | Описание |
|---|---|---|
| user_id | UUID PK/FK → users(id) | Профиль пользователя |
| theme | TEXT CHECK ('light','dark','system') | Тема интерфейса |
| audio_lang_priority | TEXT[] | Приоритет языков аудио-дорожек |
| equalizer_profile | JSONB | Настройки эквалайзера |
| playback_mode | TEXT CHECK ('gapless','crossfade','normal') | Режим воспроизведения |
| crossfade_seconds | REAL | Длительность кроссфейда |
| volume_extended | JSONB | Конфиг расширенной шкалы громкости |

### Жанры

#### `genres`

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Идентификатор жанра |
| name | TEXT UNIQUE | Название жанра |
| created_at | TIMESTAMPTZ | Создан в |

### Аудио

#### `artists`

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Исполнитель ID |
| name | TEXT | Название |
| sort_name | TEXT | Для сортировки (исключая артикли) |
| bio | TEXT | Биография |
| external_ids | JSONB | MusicBrainz, Discogs и т.п. |
| created_at / updated_at | TIMESTAMPTZ | Timestamps |

**FTS:** колонка `search_tsv` с GIN-индексом (`russian` + `simple`).  
**Fuzzy:** GIST trigram индекс на `(name)` для `%` оператора.

#### `albums`

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Альбом ID |
| title | TEXT | Название альбома |
| artist_id | UUID FK → artists(id) | NULL для compilation/unknown |
| year | INTEGER | Год выпуска |
| genre_id | UUID FK → genres(id) | Жанр |
| cover_path | TEXT | Путь к обложке в file-кэше |
| external_ids | JSONB | MusicBrainz release group ID |
| created_at / updated_at | TIMESTAMPTZ | Timestamps |

**FTS:** `search_tsv` (artist name + album title).  
**Индексы:** B-tree на `(title)`, `(artist_id)`, `(year)`, `(genre_id)`. Fuzzy: GIST trigram на `(title)`.

#### `tracks`

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Трек ID |
| path | TEXT UNIQUE | Абсолютный путь к файлу |
| size | BIGINT | Размер файла, байты |
| mtime | TIMESTAMPTZ | Время модификации (инкрементальный скан) |
| hash_head | BYTEA | SHA-256 первого ~1 МБ (обнаружение переименований) |
| title | TEXT | Название трека |
| artist_id | UUID FK → artists(id) | Исполнитель |
| album_id | UUID FK → albums(id) | Альбом |
| track_no | SMALLINT | Номер трека в альбоме |
| disc_no | SMALLINT | Номер диска |
| year | INTEGER | Год |
| genre_id | UUID FK → genres(id) | Жанр |
| duration_seconds | REAL | Длительность, секунды |
| bitrate | INTEGER | Средняя битрейт, kbps |
| format | TEXT | FLAC, MP3, OGG, AAC, OPUS, WAV... |
| bpm | INTEGER | Темп (nullable, анализируется essentia) |
| replaygain_track | REAL | REPLAYGAIN_TRACK_GAIN, dB |
| replaygain_album | REAL | REPLAYGAIN_ALBUM_GAIN, dB |
| lyrics | TEXT | Текст песни (synced — v2) |
| deleted_at | TIMESTAMPTZ | Мягкое удаление |
| created_at / updated_at | TIMESTAMPTZ | Timestamps |
| bpm_analyzed_at | TIMESTAMPTZ | Когда выполнен BPM-анализ |

**FTS:** `search_tsv` = `to_tsvector('russian', title + artist_name) || to_tsvector('simple', title + lyrics)` с GIN.  
**Индексы:** UNIQUE на `(path)`, B-tree на `(hash_head)`, `(mtime)`, `(artist_id)`, `(album_id)`, `(genre_id)`. Composite: `(artist_id, album_id, track_no)`. Partial: WHERE `deleted_at IS NULL` для активных треков; WHERE `bpm IS NOT NULL` для BPM-фильтров в smart-плейлистах.

### Видео

#### `movies`

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Фильм ID |
| path | TEXT UNIQUE | Путь к файлу |
| size, mtime, hash_head | BIGINT/TIMESTAMPTZ/BYTEA | Метаданные сканирования |
| title | TEXT | Название |
| year | INTEGER | Год |
| genre_id | UUID FK → genres(id) | Жанр |
| duration_seconds | REAL | Длительность |
| description | TEXT | Описание (из TMDB или тегов) |
| poster_path | TEXT | Путь к постеру |
| external_ids | JSONB | TMDB movie ID и т.п. |
| deleted_at / timestamps | ... | Soft delete + timestamps |

**FTS:** `search_tsv = to_tsvector('russian', title) || to_tsvector('simple', description)` с GIN.  
**Индексы:** UNIQUE на `(path)`, B-tree на `(mtime)`, `(year)`, `(genre_id)`. Partial: WHERE `deleted_at IS NULL`.

#### `series`

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Сериал ID |
| title | TEXT | Название сериала |
| description | TEXT | Описание из TMDB/TVDB |
| poster_path | TEXT | Постер |
| external_ids | JSONB | TMDB series ID, TVDB ID |
| created_at / updated_at | TIMESTAMPTZ | Timestamps |

**FTS:** `search_tsv` с GIN. **Fuzzy:** GIST trigram на `(title)`.

#### `seasons`

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Сезон ID |
| series_id | UUID FK → series(id) ON DELETE CASCADE | Родительский сериал |
| number | SMALLINT | Номер сезона |
| description | TEXT | Описание сезона |
| poster_path | TEXT | Постер сезона |
| UNIQUE(series_id, number) | | Защита от дублей |

#### `episodes`

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Эпизод ID |
| season_id | UUID FK → seasons(id) ON DELETE CASCADE | belonging to season |
| number | SMALLINT | Номер эпизода в сезоне |
| path | TEXT UNIQUE | Путь к файлу |
| size, mtime, hash_head | ... | Метаданные сканирования |
| title | TEXT | Название из тега `title` или fallback имя файла |
| duration_seconds | REAL | Длительность |
| description | TEXT | Описание |
| thumbnail_path | TEXT | Sprite-sheet превью для thumbnail seeking |
| deleted_at / timestamps | ... | Soft delete + timestamps |

**FTS:** `search_tsv = to_tsvector('russian', title)` с GIN.  
**Индексы:** UNIQUE на `(path)`, B-tree на `(season_id, number)`, `(mtime)`. Partial: WHERE `deleted_at IS NULL`.

#### `video_tracks`

Дорожки аудио и субтитров для фильмов и эпизодов.

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Идентификатор записи дорожки |
| media_type | TEXT CHECK ('movie','episode') | К какому медиа относится |
| media_id | UUID FK → movies/episodes.id | ID медиа-объекта |
| kind | TEXT CHECK ('audio','subtitle') | Тип дорожки |
| index | INTEGER | Stream index в контейнере |
| language | TEXT | ISO 639-2/B код языка |
| codec | TEXT | aac, opus, mp3, ac3, dts, vtt, srt, ass... |
| is_default | BOOLEAN DEFAULT false | Дефолтная дорожка |
| UNIQUE(media_type, media_id, kind, index) | | Защита от дублей |

#### `video_chapters`

Таймкоды глав — только для кнопок «следующая/предыдущая глава». Названия не используются в UI.

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Идентификатор главы |
| media_type | TEXT CHECK ('movie','episode') | Тип медиа |
| media_id | UUID FK → movies/episodes.id | ID медиа |
| index | INTEGER | Номер главы |
| start_seconds | REAL | Начальная секунда |
| end_seconds | REAL | Конечная секунда (NULL = до конца) |
| title | TEXT | Название (хранится но не показывается) |
| UNIQUE(media_type, media_id, index) | | Защита от дублей |

### Пользовательский контент

#### `favorites`

Избранные треки пользователя. Составной PK `(user_id, track_id)`.

#### `dislikes`

Дизлайкнутые треки. Глобальный фильтр в каталоге: `WHERE user_id NOT IN (SELECT user_id FROM dislikes WHERE track_id = tracks.id)`.  
Составной PK `(user_id, track_id)`.

#### `playlists`

Общие для обычных и smart плейлистов. Флаг `is_smart` различает типы.

#### `playlist_tracks`

Многие-ко-многим между плейлистами и треками с позицией сортировки.  
PK: `(playlist_id, track_id)`; уникальный индекс на `(playlist_id, position)`.

#### `smart_playlists`

Расширение для smart-плейлистов (`playlist_id` — PK FK). Содержит правила выборки в JSONB, режим сортировки и лимит результата.

#### `watched_episodes`

Watched-статус по эпизодам для каждого пользователя. Сохраняет позицию просмотра.  
PK: `(user_id, episode_id)`.

#### `resume_positions`

Текущее состояние аудио-сессии: очередь треков, активный индекс, позиция в секундах.  
Один ряд на пользователя (`user_id` — PK).

### Сканер

#### `scan_state`

Singleton (id = 1): отслеживает текущий корень сканирования, прогресс, статус.

#### `failed_files`

Треки/видеофайлы которые не удалось проиндексировать. Причина ошибки видна админу.

### Кэш внешних API

#### `external_api_cache`

Кэширует ответы от MusicBrainz, TMDB, TVDB, Discogs и других источников. TTL-based expiration через колонку `expires_at`. Индекс на `(source, query_hash)` для быстрого поиска кэша; partial index на просроченные записи для GC.

### История прослушиваний

#### `listening_events` ← **PARTITIONED**

Помесячное партиционирование по `started_at`. Таблица-родитель создана с `PARTITION BY RANGE (started_at)`, дочерние таблицы созданы для каждого месяца с 2025_01 до 2030_12.

| Колонка | Тип | Описание |
|---|---|---|
| id | UUID (PK) | Идентификатор события |
| user_id | UUID FK → users(id) | Пользователь |
| track_id | UUID FK → tracks(id) | Трек |
| started_at | TIMESTAMPTZ | Время начала воспроизведения |
| played_seconds | REAL | Сколько секунд проиграно |
| completed | BOOLEAN | Завершён ли трек (>50% или >4 мин) |
| context_type | TEXT CHECK (...) | playlist/album/artist/shuffle/search/smart/recommend |
| context_id | UUID | ID контекста (плейлист, альбом и т.п.) |

Индексы на родителе автоматически наследуются всеми партициями: `(user_id, started_at DESC)`, `(track_id)`, `(context_type, context_id)`.

## Зависимости между таблицами

```
users ─┬── sessions
       ├── invites (created_by)
       ├── invites (used_by)
       ├── user_settings
       ├── favorites / dislikes (via user_id)
       ├── playlists (owner_id)
       ├── watched_episodes (user_id)
       └── resume_positions (user_id)
       └── listening_events (user_id)
       └── smart_playlists rules evaluation

artists ← albums.artist_id ← tracks.album_id ...
genres ← albums.genre_id, tracks.genre_id, movies.genre_id

series → seasons.series_id → episodes.season_id
movies, episodes ── video_tracks.media_id (polymorphic via media_type)
movies, episodes ── video_chapters.media_id  (polymorphic via media_type)

playlists ── playlist_tracks.playlist_id
playlist_tracks ── playlist_tracks.track_id
smart_playlists.playlist_id = playlists.id (is_smart=true only)
favorites/dislikes ── track_id

albums.cover_path / artists.bio stored as text paths or JSONB
```

