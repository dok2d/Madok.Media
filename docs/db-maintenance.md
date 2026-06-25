# Обслуживание базы данных

## Управление партициями `listening_events`

Таблица `listening_events` использует **помесячное.range-партиционирование** по колонке `started_at`. Миграция 000009 создаёт начальные партиции на период с 2025_01 по 2030_12.

### Добавление новых партиций

Партиции нужно добавлять заранее — обычно за месяц-два до наступления целевого месяца.

#### Скрипт создания новой партиции

```sql
-- Пример для 2026_08 (август 2026)
CREATE TABLE IF NOT EXISTS listening_events_2026_08 PARTITION OF listening_events
FOR VALUES FROM ('2026-08-01') TO ('2026-09-01');
```

Для автоматизации можно использовать cron-задачу или встроенный таймер в приложении (этап 16):

```sql
DO $$
DECLARE
    next_month TEXT;
    from_date DATE;
    to_date DATE;
BEGIN
    -- Следующий месяц от последнего существующего
    SELECT MAX(partition_name::text) INTO next_month
    FROM pg_class c
    JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE c.relname LIKE 'listening_events_%'
      AND n.nspname = 'public';

    -- Парсим YYYY_MM и вычисляем следующий месяц
    -- ... (упрощённо: создаём вручную или через функцию приложения)
END$$;
```

### Удаление старых партиций

Партиции старше N месяцев можно удалить для экономии места. Данные экспортируются перед удалением:

```sql
-- Экспорт старой партиции
COPY (SELECT * FROM listening_events_2025_01) TO '/backup/listening_events_2025_01.csv' WITH CSV HEADER;

-- Отсоединяем партицию (быстро, данные остаются в таблице)
ALTER TABLE listening_events DETACH PARTITION listening_events_2025_01;

-- Удаляем таблицу-партицию
DROP TABLE listening_events_2025_01;
```

> **Важно:** `DETACH PARTITION CONCURRENTLY` доступен в PG 14+ — позволяет отсоединить без блокировки основной таблицы.

## VACUUM и ANALYZE

PostgreSQL автоматически выполняет VACUUM благодаря autovacuum daemon. Дополнительные настройки:

| Параметр | Значение | Описание |
|---|---|---|
| `autovacuum_vacuum_scale_factor` | `0.05` | Вакуумировать при 5% изменений (вместо стандартных 20%) |
| `autovacuum_analyze_scale_factor` | `0.02` | Аналитизировать при 2% изменений |
| `autovacuum_vacuum_cost_limit` | `1000` | Увеличить лимит cost для быстрого вакуума на SSD |

### Ручной VACUUM ANALYZE для больших таблиц

```sql
VACUUM ANALYZE tracks;
VACUUM ANALYZE listening_events;
VACUUM ANALYZE external_api_cache;
```

После массовых операций импорта или очистки партиций рекомендуется запускать вручную.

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

Бэкап выполняется через `pg_dump` по расписанию (см. этап 16 — operations). Рекомендации:

- **Полный бэкап:** `pg_dump --format=custom -Fc streaming_media > backup_$(date +%Y%m%d).dump`
- **Инкрементальный WAL-archive:** включить `wal_level = replica` и настроить pg_basebackup для физической репликации
- Хранить минимум 7 дней локально + выгружать в S3/облачное хранилище

