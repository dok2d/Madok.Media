# Развёртывание

## Требования

- **podman** ≥ 4.0
- **podman-compose** ≥ 1.0
- docker-compose yaml совместимость для podman-compose

## Быстрый старт

### 1. Клонировать репозиторий

```bash
git clone <repo-url>
cd madok-media
```

### 2. Настроить окружение

Скопируйте шаблон и настройте переменные:

```bash
cp .env.example .env   # если есть шаблон
```

Минимальная настройка для development:

```bash
export DB_USER=appuser
export DB_PASS=change-me-in-production
export SESSION_COOKIE_SECRET=generate-a-long-random-string-here
```

Для production обязательно измените `DB_PASS` и `SESSION_COOKIE_SECRET`.

### 3. Поднять все сервисы

```bash
podman-compose -f containers/compose.yml up -d
```

Это поднимет три контейнера:
- **proxy** (Caddy) — порты 80/443 наружу, TLS через self-signed cert.
- **app** (Go) — внутренняя сеть порт 8080.
- **db** (PostgreSQL) — внутренняя сеть порт 5432.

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
podman-compose -f containers/compose.yml -f containers/compose.gpu.yml up -d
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
# Через Caddy (HTTPS)
curl -k https://localhost/healthz
# → {"status":"ok"}

curl -k https://localhost/readyz
# → {"status":"ok"}
```

### 5. Логи

```bash
podman logs -f madok-media_app_1
```

Логи приложения выводятся в structured JSON на stdout.

## Структура томов

| Имя тома | Назначение | Путь внутри app |
|---|---|---|
| `pg_data` | Данные PostgreSQL | `/var/lib/postgresql/data` |
| `cache_covers` | Кэш обложек (размеры) | `/var/cache/covers` |
| `tmp_hls` | HLS сегменты (tmpfs) | `/tmp/hls` |
| `caddy_data` | Сертификаты Let's Encrypt | `/data` |
| `caddy_config` | Конфигурация Caddy | `/config` |

Bind mounts медиа (read-only):
- `/opt/media/audio` → контейнер: `/opt/media/audio` (ro)
- `/opt/media/video` → контейнер: `/opt/media/video` (ro)

## Production HTTPS

Для production с реальным доменом, обновите `containers/Caddyfile`:

```caddy
your.domain.com {
    tls admin@example.com   # автоматический Let's Encrypt
    ...
}
```

Удалите строку `auto_https off` и замените `tls internal`.

## Остановка и очистка

```bash
# Остановить все сервисы
podman-compose -f containers/compose.yml down

# Удалить volumes (внимание! потеря данных БД!)
podman-compose -f containers/compose.yml down -v
```
