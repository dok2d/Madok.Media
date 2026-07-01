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
