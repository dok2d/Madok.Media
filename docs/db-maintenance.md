# Обслуживание базы данных

Все команды выполняются в контейнере БД:

```bash
podman exec -it madok-media_db_1 psql -U appuser -d streaming_media
```

## Партиции `listening_events`

`listening_events` партиционирована по диапазону `started_at` — одна партиция на месяц. Миграция `000009` создала партиции на 2025–2029 (60 месяцев) и DEFAULT-партицию `listening_events_default`.

### Что происходит автоматически

Партиции создаёт само приложение (`internal/db/partitions.go`), ручной cron не нужен:

| Что | Когда |
|---|---|
| `EnsureListeningPartitions` — идемпотентно создаёт партиции на текущий месяц и 12 месяцев вперёд (`CREATE TABLE IF NOT EXISTS … PARTITION OF … FOR VALUES FROM … TO …`) | при старте приложения и далее раз в сутки (`RunPartitionMaintenance`, тикер 24 ч) |
| `adoptFromDefault` — если строки месяца уже лежат в `listening_events_default`, в одной транзакции создаёт отдельную таблицу, переносит в неё строки месяца и присоединяет её как партицию (`ATTACH PARTITION`) | при той же проверке, если `CREATE … PARTITION OF` упал из-за DEFAULT-партиции |

Запас в год означает, что при нормальной работе партиции создаются заранее и строки в DEFAULT не попадают. Ошибки логируются сообщением `partition maintenance failed`.

### Когда нужно вмешательство

- **Приложение не запускалось больше года** — строки ушли в `listening_events_default`. Следующий старт или суточный цикл выполнит `adoptFromDefault` сам; если в логе повторяется `partition maintenance failed`, устраните причину (обычно место на томе `pg_data`, права, блокировки) и перезапустите `madok-media_app_1`.
- **Нужна партиция вне окна «текущий месяц + 12»** (например, при переносе старых данных) — создайте её вручную:

  ```sql
  CREATE TABLE IF NOT EXISTS listening_events_2030_01 PARTITION OF listening_events
  FOR VALUES FROM ('2030-01-01') TO ('2030-02-01');
  ```

  Если в `listening_events_default` уже есть строки этого месяца, команда завершится ошибкой `would be violated by some row`: сначала перенесите строки из DEFAULT (как это делает `adoptFromDefault`) либо временно отложите создание — приложение само «усыновит» месяц, когда он войдёт в окно.
- **DEFAULT-партиция растёт** — значит месячные партиции не создавались. Проверьте её размер (запрос ниже); в норме он близок к нулю.

### Список партиций и размеры

```sql
SELECT c.relname AS partition,
       pg_size_pretty(pg_total_relation_size(c.oid)) AS total_size,
       pg_get_expr(c.relpartbound, c.oid) AS bound
FROM pg_inherits i
JOIN pg_class c ON c.oid = i.inhrelid
WHERE i.inhparent = 'listening_events'::regclass
ORDER BY c.relname;
```

Собственного хранилища у родительской таблицы нет, поэтому общий объём истории — сумма размеров партиций:

```sql
SELECT pg_size_pretty(sum(pg_total_relation_size(i.inhrelid))) AS total_size
FROM pg_inherits i
WHERE i.inhparent = 'listening_events'::regclass;
```

### Отсоединение и удаление старых партиций

Партиции старше нужного горизонта можно убрать. Сначала при необходимости выгрузите данные (путь должен быть доступен на запись внутри контейнера `db`, например `/tmp`):

```sql
COPY (SELECT * FROM listening_events_2025_01) TO '/tmp/listening_events_2025_01.csv' WITH CSV HEADER;
```

Затем отсоедините партицию и удалите таблицу:

```sql
-- Отсоединяем: данные остаются в отдельной таблице
ALTER TABLE listening_events DETACH PARTITION listening_events_2025_01;

-- Удаляем таблицу-партицию вместе с данными
DROP TABLE listening_events_2025_01;
```

> **Важно:**
> - `DETACH PARTITION CONCURRENTLY` (PG 14+) снижает блокировки, но **недоступен, пока у таблицы есть DEFAULT-партиция** — а `listening_events_default` создаётся миграцией `000009`, поэтому в текущей схеме команда завершится ошибкой. Обычный `DETACH` берёт `ACCESS EXCLUSIVE` на родителя на время операции (метаданные, обычно быстро) — выполняйте его в окно обслуживания, когда нет активной записи истории.
> - `DETACH` не удаляет данные: таблица остаётся самостоятельной, её можно удалить позже или оставить как архив.
> - `DROP TABLE` удаляет данные безвозвратно и освобождает место; убедитесь, что партиция больше не нужна и бэкап сделан.

## VACUUM и ANALYZE

autovacuum работает по умолчанию; отдельные `autovacuum_*` в `containers/postgres/postgresql.conf` не заданы (действуют значения PostgreSQL: scale factor 0.2/0.1, `autovacuum_vacuum_cost_limit` = -1, т.е. `vacuum_cost_limit` = 200). Если на большой активно изменяемой таблице autovacuum не успевает, параметры добавляют в этот конфиг и перезапускают `madok-media_db_1` — см. `docs/db-tuning.md`.

Ручной прогон после массовых операций (импорт, удаление партиции):

```sql
VACUUM ANALYZE tracks;
VACUUM ANALYZE listening_events;
VACUUM ANALYZE external_api_cache;
```

## Мониторинг размера таблиц

```sql
SELECT
    schemaname,
    relname AS table_name,
    pg_size_pretty(pg_total_relation_size(schemaname || '.' || relname)) AS total_size,
    n_live_tup,
    n_dead_tup,
    last_vacuum,
    last_autovacuum,
    last_analyze
FROM pg_stat_user_tables
ORDER BY pg_total_relation_size(schemaname || '.' || relname) DESC;
```

## Бэкапы

Бэкап делает отдельный sidecar-контейнер `backup` (`containers/backup/backup.sh`, образ `postgres:16.4`):

| Что | Как |
|---|---|
| Команда | `pg_dump -Fc` → `/backups/<db>_<UTC timestamp>.dump` |
| Расписание | цикл с паузой `BACKUP_INTERVAL_HOURS` (по умолчанию 12 ч) |
| Хранение | последние `BACKUP_KEEP` дампов (по умолчанию 30), более старые удаляются |
| Том | `pg_backups`; смонтирован в `backup` и в `app` как `/backups` |
| Дополнительно | инкрементальное зеркало `covers/` и `thumbnails/` (`cp -au`) в тот же том, чтобы не потерять загруженные вручную обложки |

Тот же том виден приложению, поэтому во вкладке админки «Бэкапы» можно посмотреть список дампов и размер тома, скачать дамп, загрузить свой (сохраняется с префиксом `uploaded_`) и запустить внеплановый `pg_dump` (файл `manual_<timestamp>.dump` или `.tar.gz` с обложками). Ротация sidecar'а трогает только файлы `<db>_*.dump`, поэтому загруженные и ручные копии не удаляются. Восстановление из интерфейса не выполняется — это явный `pg_restore` в контейнере БД, см. `docs/backup-restore.md`.

Ручной дамп без ожидания расписания:

```bash
podman exec -it madok-media_db_1 pg_dump -Fc -U appuser -d streaming_media -f /tmp/manual.dump
podman cp madok-media_db_1:/tmp/manual.dump ./manual.dump
```

Физический бэкап (`pg_basebackup`, `wal_level = replica`, WAL-архив) и выгрузка в S3 в базовую поставку не входят — это расширения, как и описано в `docs/backup-restore.md`.
