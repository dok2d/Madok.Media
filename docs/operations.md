# Операционное руководство

Контейнеры: `madok-media_app_1` (app), `madok-media_db_1` (db),
`madok-media_proxy_1` (Caddy), `madok-media_backup_1` (sidecar бэкапов).

## Логи
- Контейнеры пишут structured-логи в stdout: `podman logs -f madok-media_app_1`.
- Формат: `LOG_FORMAT=json` (по умолчанию) или `text` для разработки. Уровень — `LOG_LEVEL`.
- Поля записи запроса: `time`, `level`, `msg`, `method`, `path`, `status`,
  `duration_ms`, `request_id`; прочие события добавляют `error` и свои атрибуты.
- Каждый HTTP-ответ несёт заголовок `X-Request-Id` (chi RequestID); значение
  совпадает с `request_id` в логе — по нему ищите всю цепочку запроса.

## Метрики
- `GET /metrics` — Prometheus-формат. При заданном `METRICS_TOKEN` требуется
  `Authorization: Bearer <token>`; иначе 403. Query-параметр с токеном не
  поддерживается (секрет не должен попадать в логи и Referer).
- Ключевые серии: `http_requests_total{method,path,status}`,
  `http_request_duration_seconds{method,path}`, `db_pool_connections{state}`,
  `scan_progress_percent`, `scan_failed_files_total`, `lastfm_scrobbles_pending`,
  `bpm_analysis_pending`, `active_streams_hls`; плюс стандартные `go_*` (Go collector).
  `db_pool_connections` размечен состояниями `acquired` / `idle` / `total`.
- Датчики обновляются раз в 10 с; счётчики/гистограммы — на каждом запросе.
- Подключите Prometheus scrape на `/metrics`, визуализируйте в Grafana.

## Health checks
- `/healthz` — liveness (всегда 200, пока процесс жив).
- `/readyz` — readiness (200 при доступной БД, иначе 503). Миграции применяются
  до старта HTTP-сервера, поэтому успешный `/readyz` подразумевает актуальную схему.
- `/startup` — тот же обработчик, что `/readyz`; для контейнеров с долгим стартом.

## Бэкапы
- Автоматические дампы создаёт `madok-media_backup_1` (см. `backup-restore.md`).
- Кнопка **«Создать бэкап (БД + обложки)»** в админке (вкладка **«Бэкапы»**):
  приложение запускает `pg_dump` в фоне и кладёт файл в общий том `pg_backups`
  (`/backups`). Оттуда же — «Скачать» любой дамп и «Загрузить .dump / .tar.gz»
  (сохраняется с префиксом `uploaded_`, восстановление не автоматическое).
- Ручной дамп мимо админки:
  ```
  podman exec madok-media_db_1 pg_dump -Fc -U appuser -d streaming_media -f /tmp/manual.dump
  podman cp madok-media_db_1:/tmp/manual.dump ./manual.dump
  ```

## Восстановление из бэкапа
См. `docs/backup-restore.md`.

## Обслуживание в админке
- Вкладка **«Обслуживание»** (`#/admin/scanner`): диагностика сканера (статус
  прохода, прогресс, счётчики, список корней), failed-файлы с кнопками
  «Повторить»/«Игнор», список исключений.
- Раздел **«Процессы»** — очередь обслуживающих задач: scan, refresh_meta, bpm,
  essentia, ml, artist_images, cleanup, enrich, dedupe, series_covers. Задачи
  идут строго по одной, у каждой можно посмотреть статус и отменить.
  Очередь хранится в памяти: рестарт контейнера её очищает (данные не теряются —
  задачи операционные, повторяются постановкой заново).
- API очереди: `GET/POST /api/v1/admin/jobs`, `DELETE /api/v1/admin/jobs/{id}`.

## Если скан «застрял»
1. `GET /api/v1/admin/scan/status` — посмотреть `is_running`/`progress`.
2. `POST /api/v1/admin/scan/stop` — остановить (отменяет текущий проход).
3. `POST /api/v1/admin/scan/start` — перезапустить.
4. Проверьте failed-files в админке («Обслуживание») — «Повторить»/«Игнор».

## Добавление дискового пространства
- Медиа монтируется read-only; расширяйте хостовое хранилище
  (`MEDIA_AUDIO_HOST` / `MEDIA_VIDEO_HOST` или `EXTRA_MOUNT_*`) и перезапускайте
  `scan`.
- Кэши (`cache_covers`, `cache_thumbs`, `tmp_hls`, `tmp_offline`, `tag_backups`) и
  дампы (`pg_backups`) — на хостовых томах; следите за местом
  (`podman volume inspect`, сводка свободного места есть на вкладке «Бэкапы»).

## Обновление
Штатный путь — `./containers/redeploy.sh` (пересоздаёт только `app`, простой —
секунды). Подробности и откат — `docs/upgrade.md`, `docs/deployment.md`.

## Graceful shutdown
- `podman-compose down` (из каталога `containers/`) шлёт SIGTERM: сервер перестаёт принимать соединения, активным запросам даётся `SHUTDOWN_TIMEOUT` (по умолчанию 30s), HLS-ffmpeg процессы завершаются, фоновые воркеры останавливаются, пул БД закрывается.
