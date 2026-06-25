# Этап 02: Авторизация и пользователи

## Цель

Реализовать систему регистрации по инвайтам, логина, сессий (cookie для веба + bearer для API), управления учётками админом и rate limiting на чувствительных endpoints.

## Предусловия

- Этап 01 завершён (таблицы `users`, `sessions`, `invites`, `user_settings` существуют).

## Релевантные разделы SPEC

- §3 — API-first аутентификация
- §7 — Авторизация и пользователи (полный раздел)
- §18 — Безопасность (rate limit, prepared statements, cookie flags)
- §21 — Принятые решения

## Задачи

### 1. Парольный хеш

- [ ] `internal/auth/password.go`: bcrypt с cost ≥ 12.
- [ ] Функции `Hash(password string) (string, error)` и `Verify(hash, password string) bool`.

### 2. Сессии

- [ ] `internal/auth/session.go`:
  - создание сессии (генерация 32-байтового токена, base64url, запись в `sessions`);
  - проверка сессии (получение по токену, проверка `expires_at`, обновление `last_seen_at`);
  - удаление (logout).
- [ ] Срок жизни — настраиваемый через env (`SESSION_TTL`, по умолчанию 30 дней).
- [ ] Cookie: `session=<token>`, HTTP-only, Secure, SameSite=Lax.
- [ ] Bearer-токен — тот же токен в заголовке `Authorization: Bearer <token>`.
- [ ] Middleware `AuthRequired` пробрасывает `User` в `context.Context`.

### 3. Инвайт-линки

- [ ] `POST /api/v1/admin/invites` (admin only) — создаёт инвайт, возвращает `{code, url, expires_at}`.
- [ ] `expires_at = now() + 2 days` (SPEC §7).
- [ ] `code` — 24-байтовая случайная строка, base64url.
- [ ] URL вида `https://<host>/register?invite=<code>` — обрабатывается фронтендом.
- [ ] `GET /api/v1/admin/invites` — список активных инвайтов с фильтром по статусу (used/expired/active).
- [ ] `DELETE /api/v1/admin/invites/{id}` — отзыв инвайта.

### 4. Регистрация

- [ ] `POST /api/v1/auth/register` — body: `{invite_code, username, password}`.
- [ ] Логика:
  - найти инвайт по коду;
  - проверить, что не использован и не истёк;
  - в транзакции: создать пользователя, пометить инвайт `used_by`/`used_at`;
  - создать сессию, вернуть `{user, session_token}` + установить cookie.
- [ ] Валидация: username 3–32 символа, латиница/цифры/underscore; password ≥ 12 символов.
- [ ] Открытой регистрации без инвайта **нет**.

### 5. Логин и логаут

- [ ] `POST /api/v1/auth/login` — body: `{username, password}`. Возвращает `{user, session_token}` и cookie.
- [ ] `POST /api/v1/auth/logout` — удаляет текущую сессию.
- [ ] `GET /api/v1/auth/me` — возвращает текущего пользователя (для проверки фронтенда).

### 6. Управление пользователями (admin)

- [ ] `GET /api/v1/admin/users` — список с пагинацией.
- [ ] `POST /api/v1/admin/users` — создание пользователя минуя инвайт (для bootstrap).
- [ ] `PATCH /api/v1/admin/users/{id}` — изменить роль, активность.
- [ ] `DELETE /api/v1/admin/users/{id}` — мягкое удаление (`is_active=false` + анонимизация).
- [ ] `POST /api/v1/admin/users/{id}/reset-password` — генерирует и возвращает новый пароль (или принимает новый из body).

### 7. Пользовательские настройки

- [ ] `GET /api/v1/users/me/settings` — получение настроек.
- [ ] `PATCH /api/v1/users/me/settings` — обновление частичное (PATCH semantics).
- [ ] При первом входе создаётся запись `user_settings` с дефолтами.

### 8. Rate limiting

- [ ] `internal/middleware/ratelimit.go`. Token bucket или sliding window.
- [ ] На `/api/v1/auth/*`:
  - IP-based: 10 запросов в минуту.
  - Per-account на login: после 5 неудач — блокировка аккаунта на 15 минут.
- [ ] Общий API rate limit: 600 req/min/IP (настраивается).
- [ ] Хранилище: in-memory (этого достаточно для single-instance) либо PostgreSQL (для durability).

### 9. Bootstrap первого админа

- [ ] CLI команда `./server bootstrap-admin --username=admin` — создаёт первого админа, печатает сгенерированный пароль в stdout. Используется один раз после установки.
- [ ] Альтернативно — через env vars `BOOTSTRAP_ADMIN_USERNAME`/`BOOTSTRAP_ADMIN_PASSWORD` при первом старте (если в БД нет ни одного админа).

### 10. Безопасность

- [ ] CSRF: для cookie-аутентификации использовать SameSite=Lax + double-submit token либо origin-проверку.
- [ ] CORS: только origin фронтенда.
- [ ] Очистка истёкших сессий: фоновая задача раз в час (`DELETE FROM sessions WHERE expires_at < now()`).

### 11. Тесты

- [ ] Unit: bcrypt verify, генерация токенов, валидация username/password.
- [ ] Integration: полный цикл register/login/logout/refresh, rate limit срабатывает, истёкший инвайт отклоняется.

## Критерии приёмки

- [ ] Без инвайта зарегистрироваться нельзя.
- [ ] Инвайт после регистрации недействителен.
- [ ] Инвайт через 2 суток истекает.
- [ ] 5 неверных попыток подряд блокируют аккаунт на 15 минут.
- [ ] После логина GET `/api/v1/auth/me` возвращает пользователя как по cookie, так и по bearer.
- [ ] Admin может управлять учётками; не-admin получает 403 на `/api/v1/admin/*`.
- [ ] Все секреты (`SESSION_COOKIE_SECRET`, `BOOTSTRAP_ADMIN_PASSWORD`) — через env, не в коде.
- [ ] OpenAPI отражает все эндпоинты этапа.
