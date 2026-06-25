# Этап 13: История прослушиваний и межсессионность

## Цель

Реализовать запись детальной истории прослушиваний (для рекомендателя в v2 и для условий smart-плейлистов) и сохранение межсессионного состояния (очередь, активный трек, позиция).

## Предусловия

- Этап 01 (таблицы `listening_events`, `resume_positions`).
- Этап 08 (аудио-плеер).
- Этап 09 (видео-плеер).

## Релевантные разделы SPEC

- §13 — Сессии, непрерывность, история (полный раздел)

## Задачи

### 1. listening_events — запись

- [ ] **При смене трека** (или открытии видео) — `POST /api/v1/events/listening/start` с `{track_id|episode_id|movie_id, context_type, context_id}`. Возвращает `event_id`.
- [ ] **Каждые 5 секунд** во время воспроизведения — `PATCH /api/v1/events/listening/{event_id}` с `{played_seconds}`. Сервер обновляет запись.
- [ ] **При паузе, смене трека, закрытии вкладки** — `PATCH .../complete` с финальным `played_seconds` и `completed` (true если play_seconds ≥ 90% duration).
- [ ] Передача через `beforeunload` — `navigator.sendBeacon`.

### 2. Партиционирование `listening_events`

- [ ] Месячные партиции. Использовать `pg_partman` (предпочтительно) или ручное управление через миграции.
- [ ] Фоновая задача `internal/db/partitions.go`: раз в день создаёт партиции для текущего и следующего месяца (idempotent).
- [ ] Документировать в `docs/db-maintenance.md` как удалять старые партиции (например, старше 5 лет).

### 3. Резюмирование аудио (`resume_positions`)

- [ ] Структура: `(user_id PK, queue JSONB, active_index INT, position_seconds INT, updated_at)`.
- [ ] `queue` — массив `{track_id, source_context}` (информация о том, как трек попал в очередь).
- [ ] API:
  - `GET /api/v1/users/me/resume/audio` — возвращает последнее сохранённое состояние.
  - `PUT /api/v1/users/me/resume/audio` — body: `{queue, active_index, position_seconds}`. Дебаунс на клиенте — раз в 5 сек.
- [ ] При логине / открытии плеера — фронтенд тянет `resume`, восстанавливает очередь и позицию.

### 4. Резюмирование видео

- [ ] Отдельная таблица `video_resume_positions`: `(user_id, media_type, media_id, position_seconds, updated_at)` (PK составной).
- [ ] API:
  - `GET /api/v1/users/me/resume/video/{type}/{id}` — последняя позиция для этого видео.
  - `PUT /api/v1/users/me/resume/video/{type}/{id}` — body: `{position_seconds}`.
- [ ] Дебаунс — раз в 5 сек.
- [ ] При открытии видео — фронтенд получает позицию и предлагает «Продолжить».
- [ ] При достижении ≥90% длительности эпизода/фильма — фронтенд вызывает `POST /api/v1/episodes/{id}/watched` (этап 05).

### 5. Дебаунс и beforeunload

- [ ] Frontend утилита `debounce(fn, 5000)` для всех периодических вызовов.
- [ ] На `beforeunload` / `visibilitychange = hidden` — синхронная отправка через `sendBeacon` финальной позиции.

### 6. Last-played / Most-played секции

- [ ] `GET /api/v1/sections/recent-played` — простой запрос по `listening_events` с `ORDER BY started_at DESC` и DISTINCT по треку.
- [ ] `GET /api/v1/sections/most-played` — агрегация:
  ```sql
  SELECT track_id, COUNT(*) AS plays
  FROM listening_events
  WHERE user_id = $1 AND completed = true
  GROUP BY track_id
  ORDER BY plays DESC
  LIMIT 50;
  ```

### 7. Очистка старых событий

- [ ] Опциональная политика: события старше N лет (по умолчанию 5) — удаляются через DROP старых партиций.
- [ ] Это документируется, не выполняется автоматически без явного включения.

### 8. Тесты

- [ ] Unit: расчёт `completed` (порог 90%).
- [ ] Integration: цикл `start → progress → complete`, секции `recent-played` отражают новые события.
- [ ] E2E: перезагрузка страницы плеера — состояние очереди и позиции восстанавливается.

## Критерии приёмки

- [ ] При воспроизведении аудио каждые 5 секунд позиция уходит на сервер.
- [ ] При закрытии вкладки — финальная позиция сохраняется через `sendBeacon`.
- [ ] При повторном логине — очередь восстанавливается с того же трека и позиции.
- [ ] Видео при повторном открытии предлагает «Продолжить с MM:SS».
- [ ] Эпизод просмотрен ≥90% → отмечен `watched`.
- [ ] `recent-played` и `most-played` секции отражают реальное прослушивание.
- [ ] Партиции `listening_events` создаются автоматически.
