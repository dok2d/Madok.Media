# Бэкап и восстановление

## Автоматический бэкап
Контейнер `backup` (compose) каждые `BACKUP_INTERVAL_HOURS` (по умолчанию 12) делает
`pg_dump -Fc` в том `pg_backups` (`/backups/streaming_media_<timestamp>.dump`) и хранит
последние `BACKUP_KEEP` (по умолчанию 30) дампов.

Просмотр дампов:
```
podman exec streaming_backup ls -1t /backups
```

## Ручной бэкап
```
podman exec streaming_db pg_dump -Fc -U appuser -d streaming_media -f /tmp/manual.dump
podman cp streaming_db:/tmp/manual.dump ./manual.dump
```

## Восстановление
1. Остановите приложение (чтобы не было записей во время restore):
   ```
   podman-compose -f containers/compose.yml stop app
   ```
2. Восстановите дамп в чистую БД:
   ```
   podman exec -i streaming_db pg_restore -U appuser -d streaming_media --clean --if-exists /backups/<file>.dump
   ```
   (или скопируйте локальный файл в контейнер через `podman cp` перед `pg_restore`).
3. Запустите приложение:
   ```
   podman-compose -f containers/compose.yml start app
   ```
   На старте применяются недостающие миграции автоматически.

## Замечания
- `--clean --if-exists` пересоздаёт объекты; для пустой БД флаги безвредны.
- Кодировка БД должна быть UTF8 с glibc-локалью (en_US.utf8) — иначе сломается русский FTS.
- Физический бэкап (`pg_basebackup`) и выгрузку в S3 (`rclone`/`mc`) можно добавить как доп. контейнеры — вне базовой поставки.
