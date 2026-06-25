# Этап 16: Операционная готовность

## Цель

Production-ready: бэкап PostgreSQL по расписанию, метрики Prometheus, структурированное логирование, graceful shutdown с завершением активных стримов, production-конфиг compose.

## Предусловия

- Этапы 00–15.

## Релевантные разделы SPEC

- §19 — Производительность
- §20 — Операционное (полный раздел)
- §21 — Принятые решения

## Задачи

### 1. Backup PostgreSQL

- [ ] Отдельный контейнер `backup` в compose.
- [ ] Cron-задача (через `supercronic` или системный cron):
  - `pg_dump -Fc -d <database>` каждые N часов (настраиваемо, по умолчанию 12);
  - сохранение в `/backups/<timestamp>.dump`;
  - ротация: хранить последние M дампов (например, 30 ежедневных, 12 еженедельных).
- [ ] Опционально — физический бэкап через `pg_basebackup` для больших БД.
- [ ] Опционально — выгрузка в S3-совместимое хранилище через `mc` или `rclone`.
- [ ] `docs/backup-restore.md`: инструкция по восстановлению.

### 2. Метрики

- [ ] Endpoint `GET /metrics` в Prometheus формате (через `prometheus/client_golang`).
- [ ] Базовые метрики:
  - `http_requests_total{method,path,status}` (counter);
  - `http_request_duration_seconds{method,path}` (histogram);
  - `db_pool_connections{state}` (gauge);
  - `scan_progress_percent` (gauge);
  - `scan_failed_files_total` (gauge);
  - `lastfm_scrobbles_pending` (gauge);
  - `lastfm_scrobbles_total{status}` (counter);
  - `active_streams{type}` (gauge: audio, video-raw, video-hls);
  - `bpm_analysis_pending` (gauge).
- [ ] `/metrics` защищён basic auth или ограничен по IP (production).

### 3. Логирование

- [ ] Structured JSON логи (если не сделано на этапе 00).
- [ ] Поля: `timestamp`, `level`, `msg`, `request_id`, `user_id` (если есть), `error` (при error/warn).
- [ ] Уровни через `LOG_LEVEL`.
- [ ] `LOG_FORMAT`: `json` (default) или `text` (для разработки).

### 4. Graceful shutdown

- [ ] При `SIGTERM`/`SIGINT`:
  - HTTP-сервер перестаёт принимать новые соединения;
  - активные запросы получают N секунд (например, 30) на завершение;
  - активные HLS-сессии закрываются, ffmpeg-процессы отправляются `SIGTERM`;
  - фоновые воркеры (сканер, BPM, lastfm) завершают текущую задачу;
  - закрытие connection pool к PostgreSQL;
  - flush логов.
- [ ] Таймаут общий — настраиваемый через `SHUTDOWN_TIMEOUT` (по умолчанию 30 сек). По истечении — `os.Exit(1)`.

### 5. Health checks (расширение)

- [ ] `/healthz` — liveness, всегда 200, если процесс жив.
- [ ] `/readyz` — readiness, 200 если БД доступна И миграции применены.
- [ ] `/startup` — для контейнеров с долгим стартом (например, после большого восстановления БД).

### 6. PostgreSQL tuning в продакшене

- [ ] `containers/postgres/postgresql.conf` с production-настройками:
  - `shared_buffers = 25% RAM`;
  - `effective_cache_size = 50% RAM`;
  - `work_mem = 16MB`;
  - `maintenance_work_mem = 256MB`;
  - `random_page_cost = 1.1` (SSD);
  - `wal_compression = on`;
  - `max_connections = 50` (зависит от пула);
  - логирование slow queries: `log_min_duration_statement = 500`.
- [ ] Документировано в `docs/db-tuning.md`.

### 7. Reverse proxy конфиг production

- [ ] `containers/Caddyfile` (production):
  - автоматический TLS через Let's Encrypt;
  - HTTP→HTTPS редирект;
  - HSTS с длинным max-age;
  - сжатие (gzip + brotli);
  - CSP, X-Content-Type-Options, X-Frame-Options, Referrer-Policy;
  - rate limit на уровне прокси (как дополнительная защита).

### 8. CI (опционально)

- [ ] GitHub Actions / GitLab CI: lint, test, build образ.
- [ ] При push в main — сборка финального образа с tag = git sha.

### 9. Документация

- [ ] `docs/deployment.md` — полная инструкция по установке с нуля:
  - требования к хосту;
  - подготовка podman;
  - заполнение env vars;
  - первый запуск;
  - bootstrap админа;
  - подключение медиа-директорий;
  - проверка работы.
- [ ] `docs/operations.md`:
  - как смотреть логи;
  - как делать ручной бэкап;
  - как восстановиться из бэкапа;
  - как добавить дисковое пространство;
  - что делать, если скан застрял.
- [ ] `docs/upgrade.md`:
  - порядок обновления версий (приложение, БД, PostgreSQL major-версии);
  - откат при проблемах.

### 10. Финальные проверки

- [ ] Загрузка тестового набора из ~1000 файлов.
- [ ] Проверка корректности скана, метаданных, BPM-анализа.
- [ ] Smoke-test полного пользовательского сценария:
  - регистрация по инвайту;
  - воспроизведение трека;
  - лайк, дизлайк;
  - создание плейлиста (обычный и smart);
  - просмотр видео-эпизода с переключением аудио-дорожек и субтитров;
  - переход по главам;
  - выключение/включение контейнеров — состояние восстанавливается.

## Критерии приёмки

- [ ] `pg_dump` создаётся по расписанию, restore из него работает.
- [ ] `/metrics` отдаёт корректные значения, в `prometheus`/`grafana` строятся графики.
- [ ] `podman-compose down` корректно завершает все активные стримы за ≤ `SHUTDOWN_TIMEOUT`.
- [ ] HTTPS работает с автоматическим Let's Encrypt; security headers в норме.
- [ ] Документация по установке/обслуживанию/обновлению полная.
- [ ] Smoke-test полного сценария проходит.
