# Конфигурация

Все параметры задаются через **env vars**. YAML-файл пока не поддерживается (см. последний раздел).

## Переменные окружения

| Переменная | По умолчанию | Описание |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | Адрес и порт HTTP-сервера приложения (без TLS — за reverse proxy). |
| `DATABASE_URL` | `postgres://appuser:apppass@db:5432/streaming_media?sslmode=disable` | DSN подключения к PostgreSQL. Формат: `postgres://user:pass@host:port/dbname?params`. |
| `LOG_LEVEL` | `info` | Уровень логирования: `debug`, `info`, `warn`, `error`. |
| `LOG_FORMAT` | `json` | Формат логов: `json` (prod) или `text` (dev). |
| `METRICS_TOKEN` | *(пусто)* | Если задан — `/metrics` требует заголовок `Authorization: Bearer <token>` (query-параметр не принимается — секрет не должен попадать в логи и Referer). |
| `SHUTDOWN_TIMEOUT` | `30s` | Таймаут graceful-shutdown (Go duration). |
| `MEDIA_AUDIO_ROOT` | `/opt/media/audio` | Корневая директория аудио-библиотеки внутри контейнера. |
| `MEDIA_VIDEO_ROOT` | `/opt/media/video` | Корневая директория видео-библиотеки внутри контейнера. |
| `SCAN_INTERVAL` | `1h` | Считывается, но не применяется: автоматический периодический скан отключён намеренно (`internal/scanner/engine.go`, `runLoop`) — скан запускается вручную из админки или задачей очереди. |
| `SCAN_WORKERS` | `runtime.NumCPU()` | Число воркеров параллельной обработки файлов при сканировании. |
| `INOTIFY_ENABLED` | `false` | `true` — включить inotify-наблюдение за медиа-корнями для near-real-time обновлений (работает только на локальных ФС; для сетевых ФС бесполезно; остаётся ручной скан из админки). |
| `METADATA_ENABLED` | `false` (бинарь) / `true` (compose.yml) | `true` — включить фоновый BPM-анализ и обогащение из внешних API (этап 04). |
| `METADATA_INTERVAL` | `6h` | Интервал фонового цикла метаданных (Go duration). |
| `AUBIOTRACK_BIN` | `aubiotrack` (бинарь и compose.yml; в образе — из `aubio-tools`) | Бинарь aubio beat tracker для BPM. Нужен также `ffmpeg`; если любой из них не найден — BPM тихо пропускается. |
| `BPM_WORKERS` | `2` | Параллелизм BPM-анализа; тем же числом воркеров идёт ленивый ReplayGain-анализ (ffmpeg ebur128) — треки без gain ставятся в очередь при открытии плейлиста/избранного. |
| `ESSENTIA_BIN` | `essentia_streaming_extractor_music` | Путь/имя бинарника Essentia music extractor для аудио-дескрипторов (danceability, тональность, replay gain, dynamic complexity). Если не найден — анализ дескрипторов тихо пропускается, каталог работает как прежде. |
| `ESSENTIA_WORKERS` | `1` | Параллелизм анализа дескрипторов Essentia (экстрактор тяжёлый — по одному щадит сервер). |
| `ML_BIN` | `madok-ml-analyze` | Путь/имя внешнего ML-анализатора (MusiCNN-эмбеддинги + авто-теги, см. tools/madok-ml-analyze). Не найден — ML-похожесть тихо отключена. |
| `ML_WORKERS` | `1` | Параллелизм ML-анализа (TF-инференс тяжёлый). |
| `COVERS_DIR` | `/var/cache/covers` | Каталог кэша обложек (multi-size). |
| `TAGWRITE_BACKUP_DIR` | *(пусто)* (бинарь) / `/var/backups/tags` (compose.yml, том `tag_backups`) | Если задан — оригинал файла копируется сюда перед записью тегов (путь зеркалируется, первая копия никогда не перезаписывается). |
| `DB_BACKUP_DIR` | `/backups` (бинарь и compose.yml, том `pg_backups`) | Каталог дампов pg_dump (sidecar `backup`) для вкладки админки «Бэкапы»: список, скачивание, создание и загрузка дампов. Пусто — раздел отключён (`configured:false`). |
| `TAGWRITE_AUTO_GENRE` | `false` | `true` — фоновое обогащение пишет жанр из MusicBrainz (нечёткий поиск) в сами файлы. Работает только вместе с `TAGWRITE_BACKUP_DIR`; админские правки тегов пишутся всегда (с бэкапом, если каталог задан). |
| `TMDB_API_KEY` | *(пусто)* | Ключ TMDB для обогащения фильмов. Если пусто — источник отключён. |
| `HLS_DIR` | `/tmp/hls` | Каталог HLS-сегментов (рекомендуется tmpfs). |
| `HLS_IDLE_TIMEOUT` | `5m` | Простой HLS-сессии до сборки мусора сегментов (Go duration). |
| `THUMBNAILS_DIR` | `/var/cache/thumbnails` | Каталог кэша sprite-sheet превью видео. |
| `WEB_DIR` | `./web/dist` | Каталог собранной SPA (`index.html` + `assets`), которую раздаёт Go. Если сборки нет — отдаётся заглушка «frontend not built». |
| `ANDROID_APK_PATH` | `/opt/app/madok.apk` (бинарь и compose.yml) | APK для кнопки «Скачать приложение» и `/app/version`. Файла нет, он пустой или это каталог — 404, кнопка на сайте не показывается. В compose файл монтируется из `ANDROID_APK_HOST`. |
| `LASTFM_API_KEY` | *(пусто)* | Ключ Last.fm. Если пусто (или нет secret) — скробблинг отключён, UI скрыт. |
| `LASTFM_API_SECRET` | *(пусто)* | Секрет Last.fm для подписи запросов. |
| `SESSION_TTL` | `720h` | Срок жизни сессии (Go duration). По умолчанию 30 дней. |
| `SESSION_COOKIE_SECRET` | *(пусто)* | Секрет для подписи сессионных cookie. Обязателен в production. |
| `SESSION_COOKIE_SECURE` | `true` (бинарь и compose.yml) / `false` (`containers/.env.example`) | Ставить сессионной cookie флаг `Secure`. `false` — только для внутреннего развёртывания без TLS: браузеры не хранят и не шлют Secure-cookie по plain HTTP, вход молча падает. |
| `TLS_TRUSTED_PROXIES` | *(пусто)* (бинарь) / `172.16.0.0/12,10.0.0.0/8` (compose.yml) | CIDR-список IP прокси, которым доверяем заголовки `X-Forwarded-*`. Разделены запятыми. Сюда не должна попадать LAN: «доверенный» адрес клиента заставляет брать IP из клиентского `X-Real-IP` и сливает всех клиентов в один адрес. |
| `CORS_ALLOWED_ORIGINS` | *(пусто)* | Список origin'ов фронтенда через запятую (например `https://app.example.com`). Пусто = только same-origin. Используется CORS и CSRF (origin-check). |
| `AUTH_RATE_LIMIT` | `10` | Лимит запросов к `/api/v1/auth/*` на IP в минуту. |
| `AUTH_RATE_BURST` | `5` | Доп. burst-запас сверх `AUTH_RATE_LIMIT`. |
| `API_RATE_LIMIT` | `600` | Общий лимит запросов к `/api/*` на IP в минуту. |
| `ACCOUNT_LOCK_MAX` | `5` | Число неудачных логинов подряд до блокировки аккаунта. |
| `ACCOUNT_LOCK_DURATION` | `15m` | Длительность блокировки аккаунта (Go duration). |
| `BOOTSTRAP_ADMIN_USERNAME` | *(пусто)* | Имя первого админа. Для CLI `madok-media bootstrap-admin` или авто-bootstrap при старте (если админов ещё нет). |
| `BOOTSTRAP_ADMIN_PASSWORD` | *(пусто)* | Пароль первого админа. Если задан вместе с username — авто-bootstrap при старте; иначе CLI генерирует пароль. Мин. 8 символов (`auth.MinPasswordLength`). |

## Пул соединений

Пул `pgxpool` читает свои переменные напрямую в `internal/db/db.go`, а не через `config.Load`.

| Переменная | По умолчанию | Описание |
|---|---|---|
| `DB_POOL_MAX_CONNS` | `25` | Максимум соединений в пуле. |
| `DB_POOL_MIN_CONNS` | `2` | Минимум постоянно открытых соединений. |
| `DB_POOL_MAX_IDLE_TIME_SEC` | `300` | Через сколько секунд закрывается idle-соединение. |
| `DB_POOL_MAX_LIFETIME_MIN` | `30` | Максимальное время жизни соединения (минуты). |
| `DB_POOL_HEALTH_CHECK_PERIOD_SEC` | `30` | Период фоновой проверки здоровья пула (секунды). |

Подбор `max_connections` и параметров PostgreSQL — в [db-tuning.md](db-tuning.md).

## Подключение и миграции

| Переменная | По умолчанию | Описание |
|---|---|---|
| `DB_CONNECT_TIMEOUT_SEC` | `120` | Сколько секунд ждать готовности PostgreSQL при старте (ping повторяется каждые 2 с). |
| `MIGRATIONS_PATH` | `./migrations` | Каталог SQL-миграций `golang-migrate`. |

## Переменные БД (для compose.yml)

| Переменная | По умолчанию | Описание |
|---|---|---|
| `DB_USER` | `appuser` | Имя пользователя PostgreSQL. |
| `DB_PASS` | `apppass` | Пароль PostgreSQL. **Изменить в production!** |
| `DB_NAME` | `streaming_media` | Имя базы данных. |

## Прочие переменные compose (containers/.env)

| Переменная | По умолчанию | Описание |
|---|---|---|
| `HTTP_PORT` | `9000` | Публикуемый хост-порт HTTP (Caddy). Rootless podman не биндит порты <1024. |
| `HTTPS_PORT` | `9001` | Публикуемый хост-порт HTTPS (Caddy). |
| `ANALYZERS` | `none` | Аргумент сборки образа: `none`, `essentia` или `full` (см. разделы про BPM, Essentia и ML). Меняется только пересборкой. |
| `ANDROID_APK_HOST` | `/opt/media/madok.apk` | Хостовый APK, монтируется в `ANDROID_APK_PATH`. Файла нет — кнопка скрыта. |
| `BACKUP_KEEP` | `30` | Сколько дампов хранит pg_dump sidecar `backup`. |
| `BACKUP_INTERVAL_HOURS` | `12` | Интервал pg_dump sidecar (часы). |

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
медиа-дерева»: абсолютный симлинк вроде `disk2 -> /mnt/disk2/video` в контейнере не
резолвится (цель вне его namespace), поэтому цель монтируется напрямую:

```
EXTRA_MOUNT_SRC=/mnt/disk2/video
EXTRA_MOUNT_DST=/opt/media/video/disk2
EXTRA_MOUNT_MODE=ro
```

Перед этим удалите хостовый симлинк на месте `EXTRA_MOUNT_DST` (иначе bind ляжет
поверх симлинка и упадёт). Пустые `EXTRA_MOUNT_SRC/DST` → безвредный self-mount,
маунт фактически отключён.

## BPM (aubio) — бинарь уже в образе

BPM считается `aubiotrack` (aubio; в образе ставится из `aubio-tools` вместе с
`ffmpeg` на этапе сборки — отдельно включать нечего). Трек декодируется ffmpeg в
WAV, BPM — медиана интервалов между ударами. Рантайм: `AUBIOTRACK_BIN` (по
умолчанию `aubiotrack`) и `BPM_WORKERS` (`2`, тем же числом идёт ленивый
ReplayGain). `METADATA_ENABLED` включает фоновый метацикл (бинарь — `false`,
compose.yml — `true`); ручной пересчёт в админке доступен всегда. Нет
`aubiotrack`/`ffmpeg` → BPM тихо пропускается.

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

**Сборка образа:** `ANALYZERS=essentia` (или `full`, см. ниже) в `containers/.env`,
затем `podman-compose up -d --build`. Скачивается готовый статический экстрактор
(~60 МБ, без компиляции). **Рантайм:** `ESSENTIA_BIN` (по умолчанию
`essentia_streaming_extractor_music`) и `ESSENTIA_WORKERS` (`1`). Альтернативы:
свой бинарь в PATH/`ESSENTIA_BIN` (например, из образа `docker.io/mtgupf/essentia`)
или сборка из исходников — `containers/Containerfile.essentia`.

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

**Сборка образа:** `ANALYZERS=full` в `containers/.env`, затем
`podman-compose up -d --build` (образ +~1 ГБ). Ставятся python3 +
essentia-tensorflow + модель MusiCNN, скрипт `tools/madok-ml-analyze` попадает в
PATH. **Рантайм:** `ML_BIN` (по умолчанию `madok-ml-analyze`) и `ML_WORKERS`
(`1`). Вне контейнера то же самое руками: pip install essentia-tensorflow, две
модели в `MADOK_ML_MODELS` (по умолчанию `/opt/essentia-models`), скрипт в
PATH/`ML_BIN`. Затем в админке «ML-эмбеддинги» — или фоновый метацикл сам
подхватит.
Ресурсы: ~5–15 с/трек на ядро CPU, ~2 ГБ RAM во время анализа, ~5 КБ/трек в БД.

⚠️ Лицензии: essentia — AGPLv3 (вызывается отдельным процессом); готовые
модели MTG — **CC BY-NC-SA 4.0 (некоммерческое использование)**; база AutoEq
(github.com/jaakkopasanen/AutoEq) — MIT — учитывайте при развёртывании.

## YAML-конфигурация (план — пока не реализовано)

SPEC §20 предусматривает опциональный YAML-файл как fallback к env vars. На текущем
этапе конфигурация загружается **только из переменных окружения** (`internal/config.Load`).
YAML-загрузка ещё не реализована; до её появления используйте env vars (для compose —
`containers/.env`, шаблон `containers/.env.example`). Этот раздел будет обновлён,
когда YAML-fallback появится.
