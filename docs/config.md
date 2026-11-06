# Конфигурация

Все параметры задаются через **env vars** (приоритет выше). Опционально — YAML-файл (ниже по приоритету).

## Переменные окружения

| Переменная | По умолчанию | Описание |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | Адрес и порт HTTP-сервера приложения (без TLS — за reverse proxy). |
| `DATABASE_URL` | `postgres://appuser:apppass@db:5432/streaming_media?sslmode=disable` | DSN подключения к PostgreSQL. Формат: `postgres://user:pass@host:port/dbname?params`. |
| `LOG_LEVEL` | `info` | Уровень логирования: `debug`, `info`, `warn`, `error`. |
| `LOG_FORMAT` | `json` | Формат логов: `json` (prod) или `text` (dev). |
| `METRICS_TOKEN` | *(пусто)* | Если задан — `/metrics` требует `Authorization: Bearer <token>` или `?token=`. |
| `SHUTDOWN_TIMEOUT` | `30s` | Таймаут graceful-shutdown (Go duration). |
| `MEDIA_AUDIO_ROOT` | `/opt/media/audio` | Корневая директория аудио-библиотеки внутри контейнера. |
| `MEDIA_VIDEO_ROOT` | `/opt/media/video` | Корневая директория видео-библиотеки внутри контейнера. |
| `SCAN_INTERVAL` | `1h` | Интервал периодического сканирования медиа-директорий. Формат: Go duration (`30m`, `1h`, `6h`). |
| `SCAN_WORKERS` | `runtime.NumCPU()` | Число воркеров параллельной обработки файлов при сканировании. |
| `INOTIFY_ENABLED` | `false` | `true` — включить inotify-наблюдение за медиа-корнями для near-real-time обновлений (работает только на локальных ФС; для сетевых ФС бесполезно, остаётся периодический скан). |
| `METADATA_ENABLED` | `false` (бинарь) / `true` (compose.yml) | `true` — включить фоновый BPM-анализ и обогащение из внешних API (этап 04). |
| `METADATA_INTERVAL` | `6h` | Интервал фонового цикла метаданных (Go duration). |
| `BPM_WORKERS` | `2` | Параллелизм BPM-анализа; тем же числом воркеров идёт ленивый ReplayGain-анализ (ffmpeg ebur128) — треки без gain ставятся в очередь при открытии плейлиста/избранного. |
| `ESSENTIA_BIN` | `essentia_streaming_extractor_music` | Путь/имя бинарника Essentia music extractor для аудио-дескрипторов (danceability, тональность, replay gain, dynamic complexity). Если не найден — анализ дескрипторов тихо пропускается, каталог работает как прежде. |
| `ESSENTIA_WORKERS` | `1` | Параллелизм анализа дескрипторов Essentia (экстрактор тяжёлый — по одному щадит сервер). |
| `ML_BIN` | `madok-ml-analyze` | Путь/имя внешнего ML-анализатора (MusiCNN-эмбеддинги + авто-теги, см. tools/madok-ml-analyze). Не найден — ML-похожесть тихо отключена. |
| `ML_WORKERS` | `1` | Параллелизм ML-анализа (TF-инференс тяжёлый). |
| `COVERS_DIR` | `/var/cache/covers` | Каталог кэша обложек (multi-size). |
| `TAGWRITE_BACKUP_DIR` | *(пусто)* (бинарь) / `/var/backups/tags` (compose.yml, том `tag_backups`) | Если задан — оригинал файла копируется сюда перед записью тегов (путь зеркалируется, первая копия никогда не перезаписывается). |
| `TAGWRITE_AUTO_GENRE` | `false` | `true` — фоновое обогащение пишет жанр из MusicBrainz (нечёткий поиск) в сами файлы. Работает только вместе с `TAGWRITE_BACKUP_DIR`; админские правки тегов пишутся всегда (с бэкапом, если каталог задан). |
| `TMDB_API_KEY` | *(пусто)* | Ключ TMDB для обогащения фильмов. Если пусто — источник отключён. |
| `HLS_DIR` | `/tmp/hls` | Каталог HLS-сегментов (рекомендуется tmpfs). |
| `HLS_IDLE_TIMEOUT` | `5m` | Простой HLS-сессии до сборки мусора сегментов (Go duration). |
| `THUMBNAILS_DIR` | `/var/cache/thumbnails` | Каталог кэша sprite-sheet превью видео. |
| `LASTFM_API_KEY` | *(пусто)* | Ключ Last.fm. Если пусто (или нет secret) — скробблинг отключён, UI скрыт. |
| `LASTFM_API_SECRET` | *(пусто)* | Секрет Last.fm для подписи запросов. |
| `SESSION_TTL` | `720h` | Срок жизни сессии (Go duration). По умолчанию 30 дней. |
| `SESSION_COOKIE_SECRET` | *(пусто)* | Секрет для подписи сессионных cookie. Обязателен в production. |
| `TLS_TRUSTED_PROXIES` | *(пусто)* (бинарь) / `172.16.0.0/12,10.0.0.0/8` (compose.yml) | CIDR-список IP прокси, которым доверяем заголовки `X-Forwarded-*`. Разделены запятыми. Сюда не должна попадать LAN: «доверенный» адрес клиента заставляет брать IP из клиентского `X-Real-IP` и сливает всех клиентов в один адрес. |
| `CORS_ALLOWED_ORIGINS` | *(пусто)* | Список origin'ов фронтенда через запятую (например `https://app.example.com`). Пусто = только same-origin. Используется CORS и CSRF (origin-check). |
| `AUTH_RATE_LIMIT` | `10` | Лимит запросов к `/api/v1/auth/*` на IP в минуту. |
| `AUTH_RATE_BURST` | `5` | Доп. burst-запас сверх `AUTH_RATE_LIMIT`. |
| `API_RATE_LIMIT` | `600` | Общий лимит запросов к `/api/*` на IP в минуту. |
| `ACCOUNT_LOCK_MAX` | `5` | Число неудачных логинов подряд до блокировки аккаунта. |
| `ACCOUNT_LOCK_DURATION` | `15m` | Длительность блокировки аккаунта (Go duration). |
| `BOOTSTRAP_ADMIN_USERNAME` | *(пусто)* | Имя первого админа. Для CLI `madok-media bootstrap-admin` или авто-bootstrap при старте (если админов ещё нет). |
| `BOOTSTRAP_ADMIN_PASSWORD` | *(пусто)* | Пароль первого админа. Если задан вместе с username — авто-bootstrap при старте; иначе CLI генерирует пароль. Мин. 8 символов (`auth.MinPasswordLength`). |

## Переменные БД (для compose.yml)

| Переменная | По умолчанию | Описание |
|---|---|---|
| `DB_USER` | `appuser` | Имя пользователя PostgreSQL. |
| `DB_PASS` | `apppass` | Пароль PostgreSQL. **Изменить в production!** |
| `DB_NAME` | `streaming_media` | Имя базы данных. |

## Монтирование медиатеки (для compose.yml)

| Переменная | По умолчанию | Описание |
|---|---|---|
| `MEDIA_AUDIO_HOST` | `/opt/media/audio` | Хостовый путь аудио-корня (bind-mount в `/opt/media/audio`). |
| `MEDIA_VIDEO_HOST` | `/opt/media/video` | Хостовый путь видео-корня (bind-mount в `/opt/media/video`). |
| `MEDIA_AUDIO_MODE` | `ro` | Режим монтирования аудио-корня: `ro` (безопасно) или `rw`. |
| `MEDIA_VIDEO_MODE` | `ro` | Режим монтирования видео-корня: `ro` или `rw`. **`rw` нужен только** для встроенного конвертёра, который пишет результат в медиатеку (и «создать папку»). |
| `EXTRA_MOUNT_SRC` | *(пусто)* | Хостовый путь опционального доп-маунта. |
| `EXTRA_MOUNT_DST` | *(пусто)* | Путь внутри контейнера для доп-маунта. |
| `EXTRA_MOUNT_MODE` | `ro` | Режим доп-маунта: `ro`/`rw`. |

Доп-маунт (`EXTRA_MOUNT_*`) закрывает случай «папка на другом диске внутри
медиа-дерева»: абсолютный симлинк вроде `new/8T -> /mnt/8T/temp` в контейнере не
резолвится (цель вне его namespace), поэтому цель монтируется напрямую:

```
EXTRA_MOUNT_SRC=/mnt/8T/temp
EXTRA_MOUNT_DST=/opt/media/video/new/8T
EXTRA_MOUNT_MODE=ro
```

Перед этим удалите хостовый симлинк на месте `EXTRA_MOUNT_DST` (иначе bind ляжет
поверх симлинка и упадёт). Пустые `EXTRA_MOUNT_SRC/DST` → безвредный self-mount,
маунт фактически отключён.

## Аудио-дескрипторы (Essentia) — опционально

Помимо BPM (aubio), Madok умеет считать более богатые дескрипторы треков через
[Essentia](https://github.com/MTG/essentia) — `streaming_extractor_music`:
**danceability**, **тональность** (key/scale), **replay gain** (для нормализации
громкости) и **dynamic complexity**. Они делают «волну» (радио) многомернее:
настроения учитывают не только темп, но и танцевальность, а переходы между
треками — гармонию (та же тоника звучит слитно).

Всё **опционально и безопасно**: анализатор авто-детектит бинарник и тихо
простаивает, если его нет — каталог работает как прежде. Дескрипторы заполняются
в фоне (как BPM); в админке есть ручной запуск и прогресс
(`/api/v1/admin/essentia/analyze` и `…/status`). Essentia вызывается как
ОТДЕЛЬНЫЙ процесс (как ffmpeg), поэтому её AGPLv3 не «заражает» сервер.

**Включение — одна переменная в `containers/.env`:**
```
ANALYZERS=essentia   # или full (см. ниже), затем podman-compose up -d --build
```
При сборке образа скачивается готовый статический экстрактор (~60 МБ,
без компиляции). Альтернативы: свой бинарь в PATH/`ESSENTIA_BIN`
(например, из образа `docker.io/mtgupf/essentia`) или сборка из исходников —
`containers/Containerfile.essentia`.

## ML-похожесть по звучанию (MusiCNN) — опционально

Поверх дескрипторов Madok умеет считать **эмбеддинги** треков (MusiCNN,
200-мерный вектор «как это звучит») и авто-теги — внешним анализатором
`tools/madok-ml-analyze` (Python + essentia-tensorflow, CPU, GPU не нужен).
Эмбеддинги питают:
- `GET /api/v1/tracks/{id}/similar` — «похоже по звучанию»;
- волну от трека (seed) — похожесть по звучанию подмешивается в скоринг.

Поиск соседей — in-memory KNN внутри сервера (линейный скан по косинусной
близости, ~миллисекунды даже на 100k треков) — **pgvector не нужен**.
Как и все анализаторы — опционально: нет бинарника → фича тихо выключена.

**Включение — одна переменная в `containers/.env`:**
```
ANALYZERS=full       # затем podman-compose up -d --build (образ +~1 ГБ)
```
При сборке ставятся python3 + essentia-tensorflow + модель MusiCNN и скрипт
`tools/madok-ml-analyze` попадает в PATH. (Вне контейнера то же самое руками:
pip install essentia-tensorflow, две модели в `MADOK_ML_MODELS`, скрипт в
PATH/`ML_BIN`.) Затем в админке «ML-эмбеддинги» — или фоновый метацикл сам
подхватит.
Ресурсы: ~5–15 с/трек на ядро CPU, ~2 ГБ RAM во время анализа, ~5 КБ/трек в БД.

⚠️ Лицензии: essentia — AGPLv3 (вызывается отдельным процессом); готовые
модели MTG — **CC BY-NC-SA 4.0 (некоммерческое использование)** — учитывайте
при развёртывании.

## YAML-конфигурация (план — пока не реализовано)

SPEC §20 предусматривает опциональный YAML-файл как fallback к env vars. На текущем
этапе конфигурация загружается **только из переменных окружения** (`internal/config.Load`).
YAML-загрузка ещё не реализована; до её появления используйте env vars (или `.env`,
см. `.env.example`). Этот раздел будет обновлён, когда YAML-fallback появится.
