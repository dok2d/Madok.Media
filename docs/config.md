# Конфигурация

Все параметры задаются через **env vars** (приоритет выше). Опционально — YAML-файл (ниже по приоритету).

## Переменные окружения

| Переменная | По умолчанию | Описание |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | Адрес и порт HTTP-сервера приложения (без TLS — за reverse proxy). |
| `DATABASE_URL` | `postgres://appuser:apppass@db:5432/streaming_media?sslmode=disable` | DSN подключения к PostgreSQL. Формат: `postgres://user:pass@host:port/dbname?params`. |
| `LOG_LEVEL` | `info` | Уровень логирования: `debug`, `info`, `warn`, `error`. |
| `MEDIA_AUDIO_ROOT` | `/opt/media/audio` | Корневая директория аудио-библиотеки внутри контейнера. |
| `MEDIA_VIDEO_ROOT` | `/opt/media/video` | Корневая директория видео-библиотеки внутри контейнера. |
| `SCAN_INTERVAL` | `1h` | Интервал периодического сканирования медиа-директорий. Формат: Go duration (`30m`, `1h`, `6h`). |
| `SESSION_COOKIE_SECRET` | *(пусто)* | Секрет для подписи сессионных cookie. Обязателен в production. |
| `TLS_TRUSTED_PROXIES` | `172.16.0.0/12,10.0.0.0/8,192.168.0.0/16` | CIDR-список IP прокси, которым доверяем заголовки `X-Forwarded-*`. Разделены запятыми. |

## Переменные БД (для compose.yml)

| Переменная | По умолчанию | Описание |
|---|---|---|
| `DB_USER` | `appuser` | Имя пользователя PostgreSQL. |
| `DB_PASS` | `apppass` | Пароль PostgreSQL. **Изменить в production!** |
| `DB_NAME` | `streaming_media` | Имя базы данных. |

## YAML-конфигурация (опционально)

Если файл `config.yaml` существует в рабочей директории контейнера, он загружается как fallback перед env vars. Формат — flat key-value соответствующий именам структурных полей. Env vars переопределяют всё.

```yaml
# config.yaml (пример)
log_level: debug
scan_interval: 30m
session_cookie_secret: super-secret-key
tls_trusted_proxies: "172.16.0.0/12"
```
