# План: единая модель ВИДЕО на разделах-шаблонах

## Статус (2026-12)
- **A — сделано с расхождением:** таблицы `video_container`/`video_item`/`video_streams`/`video_item_chapters`/`watched_items`, `sections.parser` и FK-cascade — `migrations/000029_video_items.up.sql`; `is_builtin` не удалён, а обнулён (`migrations/000032_drop_builtin_section.up.sql`), `content_type` остался и используется для музыки (`internal/catalog/sections.go`, `web/src/api/types.ts`).
- **B — сделано, легаси не снесено:** парсеры `flat|movie|series|channel` — `internal/scanner/videoparse.go` (+`videoparse_test.go`), конвейер `indexVideoItem` — `internal/scanner/videoindex.go`; старые `insertMovie`/`webChannel` с эвристикой `youtube/` остались в `internal/scanner/process.go`.
- **C — сделано:** «Переместить» = точечный in-place re-parse `ReassignPath`/`ReassignPathAsync` (`internal/scanner/reassign.go`) с фоновым прогрессом; вызывается из `internal/catalog/sections.go` (PUT `/api/v1/admin/section-dir`).
- **D — сделано, старые маршруты живы:** `/api/v1/sections`, `/api/v1/containers/{id}`, `/api/v1/items/{id}` — `internal/catalog/handler.go`; `/api/v1/movies`, `/api/v1/series`, `/api/v1/web/*` там же не удалены, стриминг по-прежнему по `media_type/{id}` (`internal/streaming/streaming.go`).
- **E — сделано, старые страницы живы:** `SectionView`/`ContainerView`/`ItemDetail`, `AdminSections` есть; поле называется `auto_advance` (не `autoplay`), `display_type` — `grid|list|tiles|table_preview` (не `table`); `Movies`/`SeriesList`/`WebChannels`/`MusicVideos` остаются в `web/src/routes.ts`.
- **F — частично:** данные перенесены `migrations/000031_migrate_video_data.up.sql` (авто-разделы «Фильмы»/«Клипы»/«Web»/«Сериалы»), но `movies/series/seasons/episodes/video_tracks/video_chapters` не удалены; фактические имена — `video_streams` и `video_item_chapters` (в плане — `video_streams`/`video_chapters`).

## Context
Сейчас видео описано **двумя параллельными моделями**: захардкоженные категории
(`movies` с флагами `is_web`/`is_music_video`/`web_channel`, отдельные
`series/seasons/episodes`) и навешенные сверху «разделы» (`sections` +
`section_dirs` + `*.section_id`, плюс встроенный «Сериалы»). Тип контента
дублируется в 4 местах (таблица, флаги, `section.content_type`, эвристики путей в
сканере), из-за чего: сериалы — отдельная форма данных → «перенос» фильма в
сериалы = операция между таблицами через `purge+rescan`; перенос переписывает
таблицы целиком (25 c, трогает аудио на видео-операции); `hard purge` падает на FK
`listening_events` без `ON DELETE CASCADE`.

**Цель:** одна модель для видео, где **папка→раздел — единственный источник
истины**, а раздел = шаблон из трёх независимых осей (парсер / отображение /
воспроизведение). Никаких категорий в коде, флагов и эвристик. Аудио остаётся
своим доменом (`tracks/albums/artists/genres`); унифицируем только ВИДЕО.

**Решения пользователя:** только видео; пустой старт (свежая установка — 0
разделов, только домен ВИДЕО; существующие данные мигрируются в авто-созданные
разделы, которые можно переименовать/удалить); сначала план.

## Принцип
Раздел — это шаблон:
- **parser** (как из путей вывести структуру): `flat | movie | series | channel`.
- **display** (как показывать): `grid | tiles | table | list`.
- **playback**: `autoplay` (вкл/выкл), `shuffle`.

«Категории» = комбинации. Фильмы=movie+grid. Сериалы=series. Web=channel+tiles.
Клипы=flat+tiles+autoplay. Аниме=series+своё. Новый вид = новый раздел, без кода.

## Целевая модель данных (видео)
- **sections** (переработка): `id, name, domain('video'|'music'),
  parser('flat'|'movie'|'series'|'channel'), display('grid'|'tiles'|'table'|'list'),
  autoplay bool, shuffle bool, position int, created_at`.
  Удаляются `content_type`, `is_builtin` (нет встроенных).
  *(music-разделы парсер не используют — у аудио свой домен; поле остаётся для
  единообразия, по умолчанию `flat`.)*
- **section_dirs**: `path PK → section_id` (как сейчас, но это единственный
  механизм классификации).
- **video_container** (обобщённый узел-группа: сериал, сезон, канал, …):
  `id, section_id, parent_id NULL, level smallint, label text, title text,
  ordinal int, cover_id text NULL, created_at`. `UNIQUE(section_id,
  COALESCE(parent_id,'…'), title)` для upsert.
- **video_item** (любой видеофайл): `id, section_id, container_id NULL,
  path UNIQUE, size, mtime, hash_head, title, ordinal int, year int,
  duration_seconds, description, poster_path, deleted_at, created_at, updated_at`
  + FTS `search_tsv`.
- **video_streams**: аудио/субтитр-дорожки на item (перенос `video_tracks`,
  ключ `item_id`).
- **video_chapters**: главы на item.
- **watched_items**, **resume_positions_video**: просмотрено/докуда (перенос
  `watched_episodes`/видеочасти resume), ключ `item_id`.
- **Санити-фикс:** `listening_events.track_id` → `ON DELETE CASCADE` (чтобы
  «вычистить папку» с аудио-историей не падало; к видео отношения не имеет, но
  закрывает баг #5 по сути).

Иерархия: фильм = item без контейнера; сериал = container(series)→container(season)
→item(episode); канал = container(channel)→item; клип = item без контейнера.
**Переносов между таблицами нет.**

## Сканер как тонкий конвейер
Для каждого видеофайла:
1. найти раздел: ближайшая назначенная папка в `section_dirs`. **Не назначено →
   не индексируем** (пустой старт: пока папка не отнесена к разделу, видео не
   попадает в каталог). Админка показывает счётчик «вне разделов».
2. выполнить `parser` раздела — чистая функция `path → (containers[], title,
   ordinal, year)`:
   - `flat`: контейнера нет; title=имя файла.
   - `movie`: контейнера нет; title/year из «Title (Year)» папки или имени файла.
   - `series`: контейнеры [сериал]→[сезон] относительно папки раздела;
     item=эпизод; ordinal из SxxEyy / папки-сезона + номера.
   - `channel`: контейнер [папка-канал]; item=файл.
3. upsert контейнеров (по section_id+parent+title) → upsert item (container_id,
   ordinal, метаданные из ffprobe).

Никаких `youtube/`/`is_*`-эвристик. Парсеры — отдельный пакет, покрыты юнит-тестами.

## Семантика «Переместить» (папка→раздел)
1. upsert/delete `section_dirs`.
2. **Точечный re-parse только под этой папкой**: `WHERE path LIKE '<folder>/%'`.
   Для каждого `video_item` под папкой пересчитываются `section_id`,
   `container_id`, `ordinal` по парсеру нового раздела — **на месте**, без ffprobe
   (метаданные уже в БД, структура выводится из пути). Осиротевшие контейнеры
   чистятся.
3. Для крупных папок — **фоновая задача с прогрессом** (через инфраструктуру
   статуса сканера), а не один синхронный запрос.

Никаких purge/rescan/удаления строк/FK-проблем. Видео-перенос **не касается
`tracks`**.

## API (видео) — на разделах/контейнерах/элементах
- `GET /api/v1/sections?domain=video` — список разделов.
- `GET /api/v1/sections/{id}` — раздел + верхний уровень: контейнеры (если parser
  иерархический) или элементы; клиент рисует по `display`.
- `GET /api/v1/containers/{id}` — контейнер + дети (под-контейнеры или элементы).
- `GET /api/v1/items/{id}` — деталь элемента (+streams) для плеера.
- Стриминг/субтитры/главы/превью — по `item_id` (перенос существующих).
- Поиск: `video_item` + `video_container`.
- Старые `/movies`, `/series`, `/web/*` удаляются.

## Фронтенд
- Лендинг ВИДЕО = список видео-разделов (карточки). Без хардкод-категорий.
- `SectionView`: рисует по `display`; иерархичный раздел → сетка контейнеров
  (заход внутрь → дети → элемент → плеер). Обложка контейнера = `cover_id`
  (загрузка или кадр первого элемента) — решает «некрасиво/нет обложек» (#1).
- Админ-разделы: пикеры `parser`/`display`/`autoplay`/`shuffle` (= шаблоны, #3).
- Дерево «Переместить»: тот же UI, теперь — точечный re-parse с прогрессом (#4).
- Удаляются страницы Movies/Series/Web/MusicVideos (видео-часть).

## Миграция данных
- Свежая установка: 0 разделов (пустой старт).
- Существующие данные **не теряем**: миграция авто-создаёт разделы под то, что
  есть — `movies(is_web=false,is_music_video=false)`→ раздел «Фильмы»(movie);
  `series/...`→ «Сериалы»(series); `is_web`→ «Web»(channel, контейнеры из
  `web_channel`); `is_music_video`→ «Клипы»(flat) — и переносит строки в
  `video_container`/`video_item`. Эти разделы обычные (переименовать/удалить).
- В конце старые `movies/series/seasons/episodes/video_tracks` и флаги удаляются.

## Фазы
- **A — Схема**: новые таблицы (`video_container`, `video_item`, `video_streams`,
  `video_chapters`, `watched_items`); поля разделов (`parser/display/autoplay/
  shuffle`, снятие `content_type/is_builtin`); FK-cascade для `listening_events`.
  Миграции вверх/вниз, применение на живой БД.
- **B — Сканер**: пакет парсеров (`flat/movie/series/channel`) + конвейер
  «найти раздел → parser → upsert container/item»; удаление старых эвристик;
  юнит-тесты парсеров.
- **C — Перенос**: точечный in-place re-parse по папке + фоновая задача + статус;
  удаление table-wide `applySectionDirs` и purge-флоу для сериалов.
- **D — Видео-API**: эндпоинты `sections/containers/items`, стриминг/субтитры/
  главы/превью по `item_id`, поиск; снос `/movies`,`/series`,`/web`.
- **E — Фронтенд**: лендинг-разделы, `SectionView` (контейнеры/элементы),
  админ-шаблоны, дерево-перенос с прогрессом, обложки контейнеров; снос старых
  видео-страниц.
- **F — Миграция данных + снос легаси**: перенос существующих строк в новые
  таблицы (авто-разделы), удаление `movies/series/...` и флагов.

Коммит после каждой фазы. Аудио-домен (`tracks/albums/artists/genres`) и
кастомные аудио-разделы (тег `section_id`) не трогаем.

## Verification
- БД локально (`appuser/apppass/streaming_media`), миграции авто + временный
  мигратор; после A — проверить новые таблицы/поля и FK-cascade.
- Парсеры (B): юнит-тесты на layout’ы (Title (Year); Series/sNN/EE; Series/
  Season N/SxxEyy; channel/<name>/file; flat).
- Перенос (C): назначить папку разделу `series` → элементы перегруппированы в
  контейнеры на месте, без ffprobe, быстро; повторное назначение в другой раздел
  → пере-парс корректен; крупная папка → виден прогресс.
- API/фронт (D/E): раздел рисуется по display; заход в контейнер → элементы →
  плеер; поиск находит контейнеры и элементы.
- Миграция (F): существующие movies/series видны в авто-разделах и играются;
  после сноса легаси сборка/тесты зелёные.
- На каждой фазе: `go build/vet/test`, `npm run build` (svelte-check 0/0),
  `npm run test`.

## Что НЕ входит
- Перевод аудио в обобщённую модель (оставляем как есть).
- Новые внешние метадата-провайдеры, мобильный/ТВ-передел и т.п. — вне рамок.
