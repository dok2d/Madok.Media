# Операционное руководство

## Логи
- Контейнеры пишут structured-логи в stdout: `podman logs -f streaming_app`.
- Формат: `LOG_FORMAT=json` (по умолчанию) или `text` для разработки. Уровень — `LOG_LEVEL`.
- Поля: `time`, `level`, `msg`, `request_id` (+ `error` для warn/error). Каждый HTTP-ответ несёт заголовок `X-Request-Id`.

## Метрики
- `GET /metrics` — Prometheus-формат. В production защищено: задайте `METRICS_TOKEN` и обращайтесь с `Authorization: Bearer <token>` или `?token=<token>`.
- Ключевые серии: `http_requests_total`, `http_request_duration_seconds`, `db_pool_connections{state}`, `scan_progress_percent`, `scan_failed_files_total`, `lastfm_scrobbles_pending`, `bpm_analysis_pending`, `active_streams_hls`.
- Подключите Prometheus scrape на `/metrics`, визуализируйте в Grafana.

## Health checks
- `/healthz` — liveness (всегда 200, пока процесс жив).
- `/readyz` — readiness (200 при доступной БД + применённых миграциях, иначе 503).
- `/startup` — то же, что readyz; для контейнеров с долгим стартом.

## Ручной бэкап
```
podman exec streaming_db pg_dump -Fc -U appuser -d streaming_media -f /tmp/manual.dump
podman cp streaming_db:/tmp/manual.dump ./manual.dump
```
Автоматические дампы создаёт контейнер `backup` (см. `backup-restore.md`).

## Восстановление из бэкапа
См. `docs/backup-restore.md`.

## Если скан «застрял»
1. `GET /api/v1/admin/scan/status` — посмотреть `is_running`/`progress`.
2. `POST /api/v1/admin/scan/stop` — остановить (отменяет текущий проход).
3. `POST /api/v1/admin/scan/start` — перезапустить.
4. Проверьте failed-files в админ-панели (`/admin/scanner`) — «Повторить»/«Игнор».

## Добавление дискового пространства
- Медиа монтируется read-only; расширяйте хостовое хранилище и перезапускайте `scan`.
- Кэши (`cache_covers`, `tmp_hls`, `pg_backups`) — на хостовых томах; следите за местом (`podman volume inspect`).

## Graceful shutdown
- `podman-compose down` шлёт SIGTERM: сервер перестаёт принимать соединения, активным запросам даётся `SHUTDOWN_TIMEOUT` (по умолчанию 30s), HLS-ffmpeg процессы завершаются, фоновые воркеры останавливаются, пул БД закрывается.
