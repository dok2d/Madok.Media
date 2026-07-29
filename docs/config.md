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
| `METADATA_ENABLED` | `false` | `true` — включить фоновый BPM-анализ и обогащение из внешних API (этап 04). |
| `METADATA_INTERVAL` | `6h` | Интервал фонового цикла метаданных (Go duration). |
| `BPM_WORKERS` | `2` | Параллелизм BPM-анализа (essentia ресурсоёмка). |
| `ESSENTIA_BIN` | `essentia_streaming_extractor_music` | Путь/имя бинарника essentia. Если не найден — BPM-анализ тихо пропускается. |
| `COVERS_DIR` | `/var/cache/covers` | Каталог кэша обложек (multi-size). |
| `TAGWRITE_BACKUP_DIR` | *(пусто)* | Если задан — оригинал файла копируется сюда перед записью тегов. |
| `TMDB_API_KEY` | *(пусто)* | Ключ TMDB для обогащения фильмов. Если пусто — источник отключён. |
| `HLS_DIR` | `/tmp/hls` | Каталог HLS-сегментов (рекомендуется tmpfs). |
| `HLS_IDLE_TIMEOUT` | `5m` | Простой HLS-сессии до сборки мусора сегментов (Go duration). |
| `THUMBNAILS_DIR` | `/var/cache/thumbnails` | Каталог кэша sprite-sheet превью видео. |
| `LASTFM_API_KEY` | *(пусто)* | Ключ Last.fm. Если пусто (или нет secret) — скробблинг отключён, UI скрыт. |
| `LASTFM_API_SECRET` | *(пусто)* | Секрет Last.fm для подписи запросов. |
| `SESSION_TTL` | `720h` | Срок жизни сессии (Go duration). По умолчанию 30 дней. |
| `SESSION_COOKIE_SECRET` | *(пусто)* | Секрет для подписи сессионных cookie. Обязателен в production. |
| `TLS_TRUSTED_PROXIES` | `172.16.0.0/12,10.0.0.0/8,192.168.0.0/16` | CIDR-список IP прокси, которым доверяем заголовки `X-Forwarded-*`. Разделены запятыми. |
| `CORS_ALLOWED_ORIGINS` | *(пусто)* | Список origin'ов фронтенда через запятую (например `https://app.example.com`). Пусто = только same-origin. Используется CORS и CSRF (origin-check). |
| `AUTH_RATE_LIMIT` | `10` | Лимит запросов к `/api/v1/auth/*` на IP в минуту. |
| `AUTH_RATE_BURST` | `5` | Доп. burst-запас сверх `AUTH_RATE_LIMIT`. |
| `API_RATE_LIMIT` | `600` | Общий лимит запросов к `/api/*` на IP в минуту. |
| `ACCOUNT_LOCK_MAX` | `5` | Число неудачных логинов подряд до блокировки аккаунта. |
| `ACCOUNT_LOCK_DURATION` | `15m` | Длительность блокировки аккаунта (Go duration). |
| `BOOTSTRAP_ADMIN_USERNAME` | *(пусто)* | Имя первого админа. Для CLI `madok-media bootstrap-admin` или авто-bootstrap при старте (если админов ещё нет). |
| `BOOTSTRAP_ADMIN_PASSWORD` | *(пусто)* | Пароль первого админа. Если задан вместе с username — авто-bootstrap при старте; иначе CLI генерирует пароль. Мин. 12 символов. |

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

## YAML-конфигурация (план — пока не реализовано)

SPEC §20 предусматривает опциональный YAML-файл как fallback к env vars. На текущем
этапе конфигурация загружается **только из переменных окружения** (`internal/config.Load`).
YAML-загрузка ещё не реализована; до её появления используйте env vars (или `.env`,
см. `.env.example`). Этот раздел будет обновлён, когда YAML-fallback появится.
