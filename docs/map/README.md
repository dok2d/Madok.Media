# Карта проекта (машинный формат)

Назначение: сократить агенту путь от задачи до места в коде. Данные — **только** в `index.json`, `server.json`, `web.json`, `android.json`. Этот README описывает формат и не содержит сведений о коде.

Точка входа — `index.json` (`tasks`: задача → куда смотреть; `invariants`: что нельзя ломать). Детали доменов — остальные файлы.

## Схема

Валидатор: `make map-check` (= `go run ./tools/mapcheck`, входит в `make test`). Схема закрыта: неизвестные поля, многострочный текст, превышение лимитов, записи без якорей и якоря на несуществующие файлы/строки — ошибка сборки. Прозе, симптомам, инструкциям и историям в карте физически негде жить; их места: правила → `CONTEXT.md`, «как сделать» → `docs/*.md`, требования → `SPEC.md`.

Файл: `{"domain", "base"?, <коллекции>}`. `base` — префикс путей (fallback — от корня репо). Якорь: `path` | `path:N` | `path:N-M`.

| Коллекция | Поля | Смысл |
|---|---|---|
| `nodes` | `path`, `role` (≤220, 1 строка), `anchors[]?` | что где лежит |
| `edges` | `from` (существующий путь), `to`, `kind`: import/calls/uses/reads/serves | что с чем связано |
| `flows` | `id`, `title`, `steps[]` (`text` + обязательный `anchor`), ≥2 шагов | сквозной путь по коду |
| `invariants` | `text` (≤320), `anchors[]` (≥1) | что нельзя ломать |
| `tasks` | `task`, `see[]` (≥1, валидируемые пути) | маршрутизация «задача → файлы» |
| `routes` | `group`, `prefixes[]`, `count`, `anchor`, `access` | группы API-маршрутов |
| `tables` | `name`, `owner`, `migration` (номер существующей миграции), `readers[]?` | таблицы БД |
| `dtos` | `name`, `file`, `fields[]?` (только идентификаторы), `note?` | провод-имена JSON-полей |
| `screens` | `route`, `file`, `role` | экраны/страницы клиентов |
| `stores` | `name`, `file`, `role` | сторы состояния |

Дополнительно валидируются: `domain` = имя файла (`index`/`server`/`web`/`android`), `edge.kind` ∈ import/calls/uses/reads/serves, `route.access` ∈ public/auth/admin/token-or-session/mixed; лимиты полей: `title` потока ≤90, `group`/`prefix` ≤60/90, `table.name`/`owner` ≤63/160, `dto.name`/`note` ≤80/160, `screen.route` ≤120, `store.name` ≤80, `edge.from`/`to` ≤160/220; `migration` — существующий 6-значный номер.

## Чтение

Агенту: читать JSON напрямую. Выборки: `jq '.tasks[] | select(.task | test("API"))' docs/map/index.json`; `jq '.dtos[] | select(.name=="Track")' docs/map/android.json`.

## Правило ведения

Актуализация обязательна — CONTEXT.md, «Жёсткие правила → Актуализация карты проекта». Проверка свежести числами: маршруты `grep -c 'r\.\(Get\|Post\|Put\|Patch\|Delete\)' cmd/server/main.go internal/*/handler.go internal/*/admin.go` (~213), миграции `ls migrations | tail -2` (последняя 000056), web-маршруты `web/src/routes.ts`, android-экраны `NavHost` в `ui/MainActivity.kt`.
