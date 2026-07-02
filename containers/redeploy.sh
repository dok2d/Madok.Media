#!/bin/sh
# Пересборка с минимальным простоем.
#
# Прежний способ (down → build --no-cache → up) останавливал ВСЁ на всё время
# сборки: простой измерялся минутами. Здесь порядок другой:
#
#   1) образ приложения собирается ЗАРАНЕЕ, пока старый контейнер работает
#      (кэш слоёв включён: go mod download / npm ci повторяются только при
#      изменении go.mod / package-lock.json);
#   2) затем пересоздаётся ТОЛЬКО контейнер app — база, Caddy и бэкапер не
#      трогаются. Простой = graceful-стоп + старт бинарника + миграции,
#      обычно единицы секунд;
#   3) Caddy на это время придерживает входящие запросы (lb_try_duration в
#      Caddyfile) — клиенты видят короткую задержку, а не 502.
#
# .env: скрипт подтягивает его из ENV_SRC (по умолчанию каталог НАД репо, как
# в прежней ручной команде cp ../.env containers/). Уже играющая музыка/видео
# перерыва не заметит: буфер в браузере переживает секундный рестарт.
#
# Использование:  ./containers/redeploy.sh          (из корня репозитория)
#            или  ENV_SRC=/path/to/.env ./containers/redeploy.sh
set -eu
cd "$(dirname "$0")"

ENV_SRC="${ENV_SRC:-../../.env}"
if [ -f "$ENV_SRC" ]; then
  cp "$ENV_SRC" .env
fi

echo "==> Сборка образа app (сервис продолжает работать)…"
podman-compose -f compose.yml build app

echo "==> Пересоздание контейнера app…"
podman stop -t 15 madok-media_app_1 >/dev/null 2>&1 || true
podman rm madok-media_app_1 >/dev/null 2>&1 || true
podman-compose -f compose.yml up -d app

echo "==> Готово. db / proxy / backup не перезапускались."
echo "    Статус:  podman ps --format '{{.Names}}\t{{.Status}}'"
