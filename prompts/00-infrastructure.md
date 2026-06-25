# Этап 00: Инфраструктура

## Цель

Поднять базовую инфраструктуру проекта: контейнеры приложения, БД и reverse proxy, базовую структуру Go-проекта, систему конфигурации и health endpoints. На выходе — работающее podman-окружение, готовое к разработке функциональности.

## Предусловия

Нет. Это начальный этап.

## Релевантные разделы SPEC

- §2 — Стек и точки монтирования
- §3 — API-first архитектура
- §18 — Безопасность (HTTPS через прокси)
- §20 — Операционное (health, конфиг)
- §21 — Принятые архитектурные решения (версии)

## Задачи

### 1. Структура проекта Go

- [ ] Инициализировать модуль с фиксированной версией Go в `go.mod`.
- [ ] Создать структуру каталогов согласно `CONTEXT.md` («Стандарт структуры репозитория»).
- [ ] Выбрать HTTP-роутер (`chi`/`echo`/`gin`), логгер (`slog`/`zap`/`zerolog`), фронтенд-фреймворк (Svelte/SolidJS). Зафиксировать выбор в `CONTEXT.md` (раздел «Стек проекта»).

### 2. Конфигурация

- [ ] Конфиг через env vars + опциональный YAML-файл (env приоритетнее).
- [ ] Базовые параметры:
  - `LISTEN_ADDR` — адрес и порт HTTP-сервера (`:8080` по умолчанию).
  - `DATABASE_URL` — DSN PostgreSQL.
  - `LOG_LEVEL` — `debug`/`info`/`warn`/`error`.
  - `MEDIA_AUDIO_ROOT` — путь к `/opt/media/audio` (внутри контейнера).
  - `MEDIA_VIDEO_ROOT` — путь к `/opt/media/video`.
  - `SCAN_INTERVAL` — интервал сканирования (например, `1h`).
  - `SESSION_COOKIE_SECRET` — секрет для подписи сессионных cookie.
  - `TLS_TRUSTED_PROXIES` — список IP/CIDR прокси для корректной обработки `X-Forwarded-*`.
- [ ] Документировать все параметры в `docs/config.md`.

### 3. Health endpoints

- [ ] `GET /healthz` — liveness, всегда 200 OK с `{"status":"ok"}`.
- [ ] `GET /readyz` — readiness; на этом этапе — заглушка `true` (реальная проверка БД на этапе 01).
- [ ] Endpoint'ы возвращают JSON.

### 4. Логирование

- [ ] Structured JSON в stdout, уровни через `LOG_LEVEL`.
- [ ] HTTP middleware: метод, путь, статус, длительность, request_id.
- [ ] `X-Request-ID` заголовок генерируется, если не пришёл; пробрасывается во все логи запроса.

### 5. Containerfile приложения

- [ ] Multi-stage сборка:
  - builder: `golang:<точная_версия>-alpine`;
  - runtime: `alpine:<точная_версия>` либо distroless.
- [ ] В runtime установить: ffmpeg, taglib, essentia (`essentia_streaming_extractor_music`). Все версии зафиксированы.
- [ ] Non-root user.
- [ ] HEALTHCHECK команда дёргает `/healthz`.

### 6. Контейнер PostgreSQL

- [ ] `postgres:<точная_версия>-alpine`.
- [ ] Volumes: данные на постоянное хранилище.
- [ ] Env vars: `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` через secrets.
- [ ] Инициализационный скрипт включает расширения: `pg_trgm` (обязательно), `unaccent` (опционально).

### 7. Reverse proxy

- [ ] Caddy (или nginx) как отдельный контейнер.
- [ ] HTTPS: автоматический через Let's Encrypt (Caddy) или self-signed для разработки.
- [ ] Прокси на приложение по внутренней сети.
- [ ] HTTP/2, HSTS, security headers (X-Content-Type-Options, X-Frame-Options, Referrer-Policy, CSP).

### 8. podman-compose

- [ ] `containers/compose.yml`:
  - сервис `app` (Go-приложение);
  - сервис `db` (PostgreSQL);
  - сервис `proxy` (Caddy/nginx).
- [ ] Сеть: только `proxy` слушает наружу (80/443); `app` и `db` — во внутренней сети.
- [ ] Bind mounts: `/opt/media/audio` и `/opt/media/video` в `app` как **read-only**.
- [ ] Volumes: данные БД, кэш обложек, TLS-сертификаты.

### 9. Graceful shutdown

- [ ] HTTP-сервер останавливается по `SIGTERM`/`SIGINT` с таймаутом (например, 30 сек).
- [ ] Заглушки для закрытия БД и стримов (реальная реализация добавится позже).

## Критерии приёмки

- [ ] `podman-compose -f containers/compose.yml up` поднимает все три контейнера.
- [ ] `curl https://localhost/healthz` возвращает `{"status":"ok"}` через прокси.
- [ ] `curl https://localhost/readyz` возвращает 200.
- [ ] Логи приложения видны в `podman logs <app-container>` в structured JSON.
- [ ] Все версии зафиксированы в `Containerfile`, `go.mod`, `compose.yml`.
- [ ] `docs/config.md` описывает все env vars.
- [ ] `docs/deployment.md` содержит инструкцию по запуску из чистого состояния.
