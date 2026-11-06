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

# GPU-оверлей (NVENC в оффлайн-конвертации) подключается автоматически, если
# на хосте сгенерирована CDI-спека (см. compose.gpu.yml). Без этого каждый
# редеплой молча отцеплял GPU от контейнера — даже если стек когда-то
# поднимали с оверлеем — и конвертация падала на CPU, душив сервер.
# Принудительно: GPU=0 ./redeploy.sh (без GPU) или GPU=1 (с GPU, даже если
# спека лежит в нестандартном месте — тогда подключение может упасть на up).
COMPOSE="-f compose.yml"
case "${GPU:-auto}" in
  0) echo "==> GPU: отключён (GPU=0)" ;;
  1) COMPOSE="$COMPOSE -f compose.gpu.yml"
     echo "==> GPU: включён принудительно (GPU=1)" ;;
  *) if [ -f /etc/cdi/nvidia.yaml ]; then
       COMPOSE="$COMPOSE -f compose.gpu.yml"
       echo "==> GPU: найдена CDI-спека /etc/cdi/nvidia.yaml — подключаю compose.gpu.yml"
     else
       echo "==> GPU: CDI-спеки нет — конвертация будет на CPU."
       echo "    Включить: nvidia-ctk cdi generate --output=/etc/cdi/nvidia.yaml"
     fi ;;
esac

echo "==> Сборка образа app (сервис продолжает работать)…"
# ID образа до/после: старые podman-compose умеют проглотить ошибку сборки и
# молча перезапустить СТАРЫЙ образ — «обновил, а всё по-старому».
img_before=$(podman images --format '{{.ID}}' --filter 'reference=*_app' | head -1 || true)
podman-compose $COMPOSE build app
img_after=$(podman images --format '{{.ID}}' --filter 'reference=*_app' | head -1 || true)

if [ -z "$img_after" ]; then
  echo "!! Образ app не найден после сборки — сборка упала. Старый контейнер не тронут." >&2
  exit 1
fi
if [ "$img_before" = "$img_after" ]; then
  echo "!! ВНИМАНИЕ: ID образа не изменился ($img_after)." >&2
  echo "!! Либо в коде нет изменений, либо сборка упала, а podman-compose это скрыл." >&2
  echo "!! Проверьте вывод сборки выше. Продолжаю с текущим образом." >&2
fi
echo "==> Образ app: $(podman images --format '{{.Repository}}:{{.Tag}} (создан {{.Created}})' --filter 'reference=*_app' | head -1)"

echo "==> Пересоздание контейнера app…"
podman stop -t 15 madok-media_app_1 >/dev/null 2>&1 || true
podman rm madok-media_app_1 >/dev/null 2>&1 || true
# podman-compose печатает полную команду `podman run` со ВСЕМИ значениями -e,
# то есть с паролем БД, секретом сессий и паролем bootstrap-админа — и они
# оседали в терминале и в логах редеплоя. Маскируем значения секретных ключей.
podman-compose $COMPOSE up -d app 2>&1 | sed -E \
  's/(-e [A-Za-z_]*(SECRET|PASS|PASSWORD|KEY|TOKEN)[A-Za-z_]*=)[^ ]+/\1***/g; s#(postgres://[^:/]+:)[^@]+@#\1***@#g'

echo "==> Готово. db / proxy / backup не перезапускались."
echo "    Статус:  podman ps --format '{{.Names}}\t{{.Status}}'"
echo "    Версия фронтенда: консоль браузера → «Madok.Media web build: …»"
