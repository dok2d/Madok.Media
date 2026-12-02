# Бэкап и восстановление

## Автоматический бэкап
Контейнер `madok-media_backup_1` (сервис `backup`, образ `postgres:16.4`,
entrypoint `sh /backup.sh`) сразу после старта и далее каждые
`BACKUP_INTERVAL_HOURS` (по умолчанию 12) делает
`pg_dump -Fc` в общий том `pg_backups`:

```
/backups/<DB_NAME>_<UTC-timestamp>.dump      # напр. streaming_media_20261202T031500Z.dump
```

Хранятся последние `BACKUP_KEEP` (по умолчанию 30) дампов с маской
`<DB_NAME>_*.dump` — ротация не трогает ни ручные (`manual_*`), ни загруженные
(`uploaded_*`) файлы. Каталог sidecar выставляет владельцем uid 1000 (`app`) с
правами 0775, чтобы приложение могло писать туда свои дампы и загрузки.

Кроме дампов sidecar поддерживает **инкрементальные зеркала** обложек:
`/covers` → `/backups/covers` (в т.ч. загруженные вручную постеры, которых больше
нигде нет) и `/thumbnails` → `/backups/thumbnails`. Оба монтируются read-only.

Том `pg_backups` смонтирован и в `app` как `/backups` (путь задаётся
`DB_BACKUP_DIR`, по умолчанию `/backups`; в `compose.yml` переменная не
пробрасывается), поэтому дампы видны и доступны из админки без `podman cp`.

Просмотр дампов:

```
podman exec madok-media_backup_1 ls -1t /backups
```

## Бэкапы из админки
Вкладка **«Бэкапы»** (`#/admin/backups`):
- «Создать бэкап (БД + обложки)» — `pg_dump` по кнопке, в фоне; результат
  появляется в списке
  (`manual_<ts>.dump`, а при наличии обложек — `manual_<ts>.tar.gz` с
  `database.dump` + `covers/` внутри).
- Скачивание любого файла из `/backups`.
- Загрузка внешнего дампа (multipart-поле `file`, до 8 ГиБ). Файл сохраняется с
  префиксом `uploaded_` и **не восстанавливается автоматически** — restore
  выполняется вручную (ниже).
- Рядом со списком — свободное место по смонтированным дискам.

## Ручной бэкап
Через админку (см. выше) или из контейнера БД (имя БД — `DB_NAME` из
`containers/.env`, по умолчанию `streaming_media`):

```
podman exec madok-media_db_1 pg_dump -Fc -U appuser -d streaming_media -f /tmp/manual.dump
podman cp madok-media_db_1:/tmp/manual.dump ./manual.dump
```

## Восстановление
1. Остановите приложение (чтобы не было записей во время restore):
   ```
   cd containers && podman-compose stop app
   ```
2. Доставьте дамп в контейнер БД (том `pg_backups` смонтирован только в `app` и
   `backup`, не в `db`):
   ```
   podman cp madok-media_app_1:/backups/<file>.dump ./restore.dump
   podman cp ./restore.dump madok-media_db_1:/tmp/restore.dump
   ```
3. Восстановите дамп:
   ```
   podman exec -i madok-media_db_1 pg_restore -U appuser -d streaming_media \
     --clean --if-exists /tmp/restore.dump
   ```
4. Запустите приложение:
   ```
   cd containers && podman-compose start app
   ```
   На старте применяются недостающие миграции автоматически (в логе
   `applied migrations from N to M`); `/readyz` должен отвечать 200.

Архив `manual_*.tar.gz`: распакуйте, восстановите `database.dump` тем же
`pg_restore` (файл уже локально — нужен только `podman cp` и шаг 3), затем
разложите `covers/` обратно в кэш обложек:

```
tar -xzf manual_<ts>.tar.gz
podman cp ./database.dump madok-media_db_1:/tmp/restore.dump
podman cp ./covers/. madok-media_app_1:/var/cache/covers/
```

## Замечания
- `--clean --if-exists` пересоздаёт объекты; для пустой БД флаги безвредны.
- Кодировка БД должна быть UTF8 с glibc-локалью (en_US.utf8) — иначе сломается
  русский FTS. Она задаётся при инициализации тома (`POSTGRES_INITDB_ARGS` в
  `containers/compose.yml`); менять её после создания `pg_data` нельзя — только
  пересоздать том и восстановить дамп.
- Приложение никогда не восстанавливает БД само: restore — всегда явная
  операция оператора.
- Физический бэкап (`pg_basebackup`) и выгрузку в S3 (`rclone`/`mc`) можно
  добавить как доп. контейнеры — вне базовой поставки.
