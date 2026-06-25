# Этап 14: Last.fm — скробблинг

## Цель

Интегрировать только скробблинг с Last.fm: отправка `now playing` и `scrobble` с соблюдением правил Last.fm, offline-очередь при недоступности сервиса, per-user API токен.

## Предусловия

- Этап 13 (listening_events).
- Этап 02 (`users.lastfm_token`).

## Релевантные разделы SPEC

- §6 — Last.fm (полный раздел)
- §21 — Принятые решения

## Задачи

### 1. Получение токена Last.fm

- [ ] В настройках профиля — кнопка «Подключить Last.fm».
- [ ] Last.fm Web Auth flow:
  - `POST /api/v1/users/me/lastfm/auth-url` — возвращает `https://www.last.fm/api/auth/?api_key=<key>&cb=<callback>`;
  - редирект на Last.fm;
  - после одобрения — Last.fm редиректит на `<callback>?token=<request_token>`;
  - фронтенд вызывает `POST /api/v1/users/me/lastfm/session` с `{token}`;
  - бэкенд обменивает request_token на session_key через Last.fm API method `auth.getSession`;
  - session_key сохраняется в `users.lastfm_token` (зашифрованно).
- [ ] `DELETE /api/v1/users/me/lastfm/session` — отключение.
- [ ] `GET /api/v1/users/me/lastfm/status` — проверка подключения.

### 2. Now playing

- [ ] При старте воспроизведения трека (этап 13, событие listening start) — если у пользователя подключён Last.fm:
  - вызвать Last.fm метод `track.updateNowPlaying` с `artist`, `track`, `album`, `duration`.
  - тайм-аут 5 сек, retry один раз.
- [ ] Только для **аудио** треков (видео не скробблится).

### 3. Scrobble

- [ ] Правило Last.fm: трек засчитывается, если `played_seconds >= 30` **И** (`played_seconds >= duration/2` **ИЛИ** `played_seconds >= 240`).
- [ ] Проверка по `listening_events`: при `complete`-вызове (этап 13), если условия выполнены — поставить задачу на скробблинг.
- [ ] Last.fm метод `track.scrobble` с обязательным `timestamp` (unix-секунды старта трека).

### 4. Offline queue

- [ ] Если Last.fm недоступен (timeout, 5xx, сетевая ошибка):
  - запись о скроббле помещается в таблицу `lastfm_pending_scrobbles`: `(id, user_id, artist, track, album, duration, timestamp, retries, last_attempt_at)`;
  - воркер раз в минуту пытается отправить буферизованные скробблы;
  - после успешной отправки — `DELETE`;
  - после N неудач (например, 20) — пометка `failed` для отдельной обработки.
- [ ] Last.fm поддерживает batch-скробблы (до 50 треков за раз) — использовать при бэк-логе.

### 5. Корректность данных

- [ ] Перед скробблом проверять, что у трека есть `artist` и `title` (без них Last.fm отклонит).
- [ ] `album` — опционально.
- [ ] Корректное экранирование (Last.fm API использует form-encoded body).

### 6. Конфигурация

- [ ] Env vars: `LASTFM_API_KEY`, `LASTFM_API_SECRET` — общие для приложения. Если не заданы — Last.fm функционал недоступен, UI скрывает раздел.

### 7. Тесты

- [ ] Unit: правило 30sec / 50% / 240sec.
- [ ] Integration: mock Last.fm сервер (отвечает 200 / 500 / timeout). Проверка offline queue.

## Критерии приёмки

- [ ] Подключение Last.fm через UI работает (получение session_key).
- [ ] `now playing` обновляется в профиле Last.fm при начале воспроизведения.
- [ ] Скробл попадает в Last.fm после удовлетворения условий (30 сек + 50% или 4 мин).
- [ ] При отключенной сети — скробблы накапливаются в `lastfm_pending_scrobbles` и отправляются после восстановления.
- [ ] Видео не скробблится.
