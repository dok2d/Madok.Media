# Развёртывание

## Требования

- **podman** ≥ 4.0
- **podman-compose** ≥ 1.0
- docker-compose yaml совместимость для podman-compose

Команды `podman-compose` выполняются из каталога `containers/` (там лежат
`compose.yml` и `.env`). Относительный путь из корня репозитория
(`-f containers/compose.yml`) в podman-compose 1.3 не работает: утилита
переходит в каталог compose-файла раньше, чем открывает его. Поэтому во всех
примерах ниже команда запускается после `cd containers` (из корня репозитория —
`cd containers && podman-compose ...`).

## Быстрый старт

### 1. Клонировать репозиторий

```bash
git clone https://github.com/dok2d/Madok.Media.git   # или git@github.com:dok2d/Madok.Media.git
cd Madok.Media
```

### 2. Настроить окружение

Все переменные развёртывания задаются в файле `containers/.env`; `containers/compose.yml`
читает его из своего каталога (не из текущего каталога shell). Шаблон:

```bash
cp containers/.env.example containers/.env
```

`containers/.env` в git не попадает и переживает переключение ветвей. Если файл
должен лежать в другом месте — подставляйте его явно: `--env-file path/to/.env`.

Минимальный набор для рабочего экземпляра:

| Переменная | Значение |
|---|---|
| `DB_PASS` | пароль PostgreSQL. Зашивается в том `pg_data` **при первой инициализации**: позже смена требует пересоздания тома (`down -v`) |
| `SESSION_COOKIE_SECRET` | ≥ 32 символов, `openssl rand -hex 32`. Пустое значение — сервер сгенерирует эфемерный секрет (предупреждение в логе), токены медиа / last.fm будут ломаться при рестарте; короче 32 символов — контейнер не запустится |
| `MEDIA_AUDIO_HOST`, `MEDIA_VIDEO_HOST` | пути к медиатеке на хосте (по умолчанию `/opt/media/audio`, `/opt/media/video`) |

Опционально:

- `HTTP_PORT` / `HTTPS_PORT` — публикуемые порты (по умолчанию `9000` / `9001`).
- `BOOTSTRAP_ADMIN_USERNAME` + `BOOTSTRAP_ADMIN_PASSWORD` (≥ 8 символов) — первый админ создаётся при старте.
- `SESSION_COOKIE_SECURE` — `true` при доступе по HTTPS (значение по умолчанию в `compose.yml`; в `.env.example` стоит `false` — переключите на `true`). По plain HTTP обязательно `false`, иначе браузер не сохранит cookie и логин молча не сработает.
- `ANALYZERS`, `BACKUP_KEEP`, `BACKUP_INTERVAL_HOURS`, `METRICS_TOKEN` и остальные — см. `docs/config.md`.

Значения не нужно экспортировать в shell: compose подставляет их из `containers/.env`
через `${VAR:-default}`.

### 3. Поднять все сервисы

```bash
cd containers
podman-compose up -d --build
```

Первый запуск собирает образ `app` (несколько минут). Поднимаются четыре сервиса
(проект compose — `madok-media`, отсюда имена контейнеров):

| Сервис | Контейнер | Роль |
|---|---|---|
| `proxy` | `madok-media_proxy_1` | Caddy 2.8.4, единственная точка входа; наружу публикует `${HTTP_PORT:-9000}` → `:80` и `${HTTPS_PORT:-9001}` → `:443` |
| `app` | `madok-media_app_1` | Go-сервер: API, раздача SPA, медиа-стриминг; слушает `:8080`, наружу порт не публикуется |
| `db` | `madok-media_db_1` | PostgreSQL 16.4, `:5432`, только внутренняя сеть |
| `backup` | `madok-media_backup_1` | sidecar: `pg_dump` по расписанию + зеркала обложек |

> **Порты по умолчанию — 9000/9001, а не 80/443.** Rootless podman не может
> забиндить на хосте порт < 1024 без `net.ipv4.ip_unprivileged_port_start`.
> Чтобы отдавать сервис на 80/443:
>
> ```bash
> # в containers/.env: HTTP_PORT=80, HTTPS_PORT=443
> sudo sysctl -w net.ipv4.ip_unprivileged_port_start=80
> # постоянно:
> echo 'net.ipv4.ip_unprivileged_port_start=80' | sudo tee /etc/sysctl.d/99-podman-ports.conf
> ```
>
> Альтернатива — оставить 9000/9001 и поставить перед podman системный
> reverse proxy (nginx/Caddy на хосте) либо проброс файрволом.

> **Важно: доступ по HTTPS (HTTP/2).** Caddy по HTTPS отдаёт HTTP/2 с
> мультиплексированием — это снимает лимит браузера в 6 соединений на origin.
> При доступе по **plain HTTP/1.1** (или через dev-сервер Vite) всплеск запросов
> при перезагрузке соседней вкладки может на ~0.5 c «занять» все соединения и
> прервать аудио-стрим. Всегда открывайте UI по HTTPS. (Фронт дополнительно
> коалесит одновременные одинаковые GET, уменьшая всплеск.)

### 3а. GPU (NVENC) для конвертации видео — опционально, но важно

Оффлайн-конвертация для мобильного клиента кодирует HEVC. С GPU это NVENC
(минуты, CPU свободен); без GPU — фолбэк на libx265, который занимает CPU
на **часы** (порогом отсечки служит nice + лимит в половину ядер, но на GPU
всё равно на порядок быстрее).

Однократно на хосте:

```bash
# 1) драйвер работает: nvidia-smi
# 2) установлен nvidia-container-toolkit
# 3) сгенерировать CDI-спеку (ПОВТОРЯТЬ после каждого обновления драйвера):
sudo nvidia-ctk cdi generate --output=/etc/cdi/nvidia.yaml
```

Поднимать стек с оверлеем:

```bash
cd containers
podman-compose -f compose.yml -f compose.gpu.yml up -d
```

`containers/redeploy.sh` подключает `compose.gpu.yml` автоматически, если
`/etc/cdi/nvidia.yaml` существует (принудительно: `GPU=1` / `GPU=0`).
**Подъём голым `compose.yml` отцепляет GPU от контейнера** — конвертация
молча уйдёт на CPU (в логе: `NVENC недоступен, откат на CPU` /
`Cannot load libcuda.so.1`).

Проверка после старта:

```bash
podman exec madok-media_app_1 sh -c \
  'ls /usr/lib/x86_64-linux-gnu/libcuda.so.1 && \
   ffmpeg -hide_banner -f lavfi -i testsrc2=size=1280x720:rate=30 -t 2 \
     -c:v hevc_nvenc -f null -' && echo NVENC OK
```

Замечание: NVENC-сессии нужна свободная VRAM (~300–500 МБ на 1080p). Если
видеопамять занята (например, LLM-сервером), NVENC откажет — приложение
откатится на CPU с кулдауном 10 минут и повторит попытку на следующих
заданиях.

### 4. Проверить работоспособность

```bash
# через Caddy (HTTPS, самоподписанный сертификат — поэтому -k)
curl -k https://localhost:9001/healthz
# → {"status":"ok"}

curl -k https://localhost:9001/readyz
# → {"status":"ok"}   (503 {"status":"error"} — БД недоступна)

# то же по HTTP
curl http://localhost:9000/healthz
```

`/readyz` пингует БД; миграции применяются до старта HTTP-сервера, поэтому 200
означает и доступную БД, и актуальную схему. `/startup` — тот же обработчик.

Метрики:

```bash
curl -k -H "Authorization: Bearer $METRICS_TOKEN" https://localhost:9001/metrics
```

Без `METRICS_TOKEN` `/metrics` открыт (в логе предупреждение). Поддерживается
только заголовок `Authorization: Bearer`, query-параметр не принимается.

### 5. Первый вход

Создайте первого администратора одним из способов:

```bash
# A) заранее в containers/.env (до первого старта):
#    BOOTSTRAP_ADMIN_USERNAME=admin
#    BOOTSTRAP_ADMIN_PASSWORD=<≥8 символов>

# B) CLI в уже запущенном контейнере (пароль генерируется и печатается):
podman exec -it madok-media_app_1 madok-media bootstrap-admin --username=admin
```

Дальше все остальные пользователи заводятся **только по инвайтам**: админ
создаёт приглашение в разделе «Пользователи» админ-панели и передаёт ссылку.
Самостоятельная регистрация без инвайта закрыта.

### 6. Логи

```bash
podman logs -f madok-media_app_1
```

Логи приложения выводятся в structured JSON на stdout (`LOG_FORMAT`).

## Структура томов

| Имя тома | Назначение | Путь внутри контейнера |
|---|---|---|
| `pg_data` | данные PostgreSQL | `db`: `/var/lib/postgresql/data` |
| `pg_backups` | дампы БД + зеркала обложек | `app`: `/backups`, `backup`: `/backups` |
| `cache_covers` | кэш обложек (в т.ч. загруженные вручную) | `app`: `/var/cache/covers`, `backup`: `/covers` (ro) |
| `cache_thumbs` | спрайты превью для перемотки | `app`: `/var/cache/thumbnails`, `backup`: `/thumbnails` (ro) |
| `tmp_hls` | сегменты HLS | `app`: `/tmp/hls` |
| `tmp_offline` | результаты оффлайн-конвертации (чистится при старте) | `app`: `/tmp/madok-offline` |
| `tag_backups` | оригиналы файлов перед записью тегов | `app`: `/var/backups/tags` |
| `caddy_data` | сертификаты и состояние Caddy | `proxy`: `/data` |
| `caddy_config` | конфигурация Caddy | `proxy`: `/config` |

Bind mounts медиа (по умолчанию read-only):

- `${MEDIA_AUDIO_HOST:-/opt/media/audio}` → `/opt/media/audio` (`MEDIA_AUDIO_MODE`, по умолчанию `ro`)
- `${MEDIA_VIDEO_HOST:-/opt/media/video}` → `/opt/media/video` (`MEDIA_VIDEO_MODE`, по умолчанию `ro`)
- `${ANDROID_APK_HOST:-/opt/media/madok.apk}` → `/opt/app/madok.apk` (ro) — файл для кнопки «Скачать приложение»; если файла нет, кнопка не показывается
- опциональный `EXTRA_MOUNT_SRC` → `EXTRA_MOUNT_DST` — дополнительный каталог внутри медиа-дерева

Пути в `containers/.env` должны указывать на реальную медиатеку, иначе compose
смонтирует `/opt/media` по умолчанию и сканер ничего не найдёт.

## Опциональные аудио-анализаторы (ANALYZERS)

`ANALYZERS` — аргумент **сборки** образа (`none` | `essentia` | `full`,
по умолчанию `none`). Меняется в `containers/.env` и требует пересборки:

```bash
cd containers
podman-compose build app
podman-compose up -d
```

`none` — лёгкий образ; `essentia` — дескрипторы (danceability, тональность,
replay gain); `full` — + ML-эмбеддинги для похожести (образ ~1 ГБ). Подробности,
пути к бинарям и параллелизм — `docs/config.md`.

## Обновление (штатный путь)

```bash
./containers/redeploy.sh   # из корня репозитория
```

Скрипт собирает образ `app` **при работающем сервисе**, затем пересоздаёт
только контейнер `madok-media_app_1`; `db`, `proxy` и `backup` не трогаются.
Простой — единицы секунд, Caddy в это время придерживает запросы (`lb_try_duration 15s`)
и клиенты видят задержку, а не 502. GPU-оверлей подключается автоматически при
наличии `/etc/cdi/nvidia.yaml` (`GPU=0`/`GPU=1` — принудительно). Источник `.env`
— `ENV_SRC` (по умолчанию `../../.env`, т.е. рядом с каталогом репозитория;
для `.env` в корне репозитория — `ENV_SRC=../.env`). Если источник задан и
существует, он копируется в `containers/.env`; иначе уже лежащий там `.env`
остаётся нетронутым. Секреты в выводе `podman-compose` маскируются.

Скрипт предупреждает, если ID образа после сборки не изменился (podman-compose
умеет проглотить ошибку сборки и перезапустить старый образ).

Порядок и откат при обновлении кода/БД — `docs/upgrade.md`.

## Production HTTPS

В базовой поставке TLS самоподписанный: в `containers/Caddyfile` глобальный блок
содержит `auto_https off`, а сайт `:443` — `tls internal`. Браузер будет ругаться
на сертификат; для локальной сети это ожидаемо.

Для реального домена с Let's Encrypt:

1. Уберите `auto_https off` из глобального блока.
2. Замените оба блока (`:80` и `:443`) одним блоком с доменом, удалите
   `tls internal` и добавьте HSTS (Caddy сам сделает редирект с HTTP на HTTPS):

   ```caddy
   {
   	email admin@example.com   # плейсхолдер — укажите свой
   }

   your.domain.com {
   	import secfns
   	header Strict-Transport-Security "max-age=31536000; includeSubDomains"
   	reverse_proxy app:8080 {
   		lb_try_duration 15s
   		lb_try_interval 500ms
   		header_up X-Real-IP {remote_host}
   	}
   }
   ```

3. Пробросьте 80/443 на хост (см. раздел про порты) — ACME нужен входящий 80.
4. Перезапустите proxy: `cd containers && podman-compose up -d proxy`.

Заголовки безопасности заданы в `Caddyfile` (`import secfns`), CSP отправляет
само приложение.

## Остановка и очистка

```bash
cd containers

# Остановить все сервисы
podman-compose down

# Удалить volumes (внимание! потеря данных БД!)
podman-compose down -v
```
