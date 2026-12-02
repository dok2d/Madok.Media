# Пошаговый план разработки

Документ — операционная карта для разработки. Содержит этапы в порядке выполнения, их зависимости и ссылки на детальные промпты в `prompts/`.

**Связанные документы:**
- `SPEC.md` — полная спецификация продукта (что должно получиться).
- `CONTEXT.md` — общие правила для агента, действующие на всех этапах.
- `prompts/NN-name.md` — детальное описание каждого этапа.

## Граф зависимостей

```
00-infrastructure
   ↓
01-database ──────────→ 02-auth ──────────────→ 05-api-core
   ↓                                                ↓
   ├──→ 03-scanner ──→ 04-metadata-enrichment ──→ 06-streaming
   ↓                                                ↓
07-frontend-shell ──────────────────────────────→ 08-audio-player
                                                    ↓
                                                 09-video-player
                                                    ↓
                                                 10-catalog-search
                                                    ↓
                                                 11-playlists
                                                    ↓
                                                 12-smart-playlists
                                                    ↓
                                                 13-history-sessions
                                                    ↓
                                                 14-lastfm
                                                    ↓
                                                 15-admin-panel
                                                    ↓
                                                 16-operations
```

## Этапы

| № | Этап | Промпт | Статус |
|---|---|---|---|
| 00 | Инфраструктура: контейнеры, базовая структура Go, health | `prompts/00-infrastructure.md` | ☑ |
| 01 | База данных: схема, миграции, индексы, FTS | `prompts/01-database.md` | ☑ |
| 02 | Авторизация: учётки, сессии, invite-линки, rate limit | `prompts/02-auth.md` | ☑ |
| 03 | Сканер медиа: обход, `.empty`, парсер сериалов, инкрементальность | `prompts/03-scanner.md` | ☑ |
| 04 | Метаданные: tag-write, BPM, внешние API, обложки | `prompts/04-metadata-enrichment.md` | ☑ |
| 05 | Базовый REST API + OpenAPI + поиск через PG FTS | `prompts/05-api-core.md` | ☑ |
| 06 | Стриминг: аудио (Range), видео (raw + HLS), session-bound URLs | `prompts/06-streaming.md` | ☑ |
| 07 | Фронтенд-каркас: SPA, persistent player, темы, hotkeys | `prompts/07-frontend-shell.md` | ☑ |
| 08 | Аудио-плеер: воспроизведение, очередь, EQ, gapless, шкала громкости | `prompts/08-audio-player.md` | ☑ |
| 09 | Видео-плеер: HLS, multi-audio, субтитры, главы, thumbnail seeking | `prompts/09-video-player.md` | ☑ |
| 10 | Каталог и поиск: представления, фильтры, секции | `prompts/10-catalog-search.md` | ☑ |
| 11 | Обычные плейлисты: CRUD, шаринг, импорт/экспорт | `prompts/11-playlists.md` | ☑ |
| 12 | Smart-плейлисты: конструктор правил, заморозка | `prompts/12-smart-playlists.md` | ☑ |
| 13 | История прослушиваний и межсессионность | `prompts/13-history-sessions.md` | ☑ |
| 14 | Last.fm скробблинг + offline queue | `prompts/14-lastfm.md` | ☑ |
| 15 | Админ-панель: пользователи, инвайты, failed-files | `prompts/15-admin-panel.md` | ☑ |
| 16 | Операционное: бэкап, метрики, логи, production-конфиг | `prompts/16-operations.md` | ☑ |

## Статус на 2026-12

### Скоуп v2 (SPEC §22)

- **Нативный мобильный клиент — сделан**: Android-приложение для телефона и Android TV (`android-app/app/src/main/java/media/madok/app/ui/MainActivity.kt`, LEANBACK_LAUNCHER в `android-app/app/src/main/AndroidManifest.xml`), APK публикуется в корне репозитория (`madok.apk`); исходники — в отдельном репозитории `android-app/` (в `.gitignore`), карта — `docs/map/android.json`.
- **Оффлайн-режим — сделан**: оффлайн-кэш и загрузки в клиенте — `android-app/app/src/main/java/media/madok/app/data/CacheStore.kt`; оффлайн-конвертация видео на сервере — `internal/convert/offline.go`.
- **Рекомендательная система — сделана** в виде «Моей волны», волны по треку и похожих треков: `internal/catalog/wave.go`, `internal/catalog/taste.go`, `internal/catalog/similarity.go`; алгоритм — `docs/wave.md`.
- **Synced lyrics — не сделаны**: `/api/v1/tracks/{id}/lyrics` отдаёт только обычный текст из тегов, `{"lyrics": "..."}` (`internal/catalog/music.go`); веб-плеер показывает его без таймкодов в `<pre>` (`web/src/lib/Player.svelte`), сканер сохраняет только unsynced-текст (`internal/scanner/metadata.go`).

### Хронология после этапов

- Android-клиент: телефон → Android TV, LAN-пульт (телефон ↔ ТВ), «звук в наушниках», Cast/DLNA, оффлайн-кэш, эквалайзер/AutoEq.
- Dolby Vision/HDR в вебе и клиенте; превью в SDR — `internal/hdr/`.
- Волна на эмбеддингах — `internal/catalog/wave.go`, `internal/catalog/similarity.go`.
- Аудиты безопасности и корректности 2026-11 (сервер, web-движок, клиент), после них — регулярные сборки APK (v3.5.x).

### Бэклог

Новый бэклог в этом файле не ведётся. Черновик замечаний по UX — `1.md`; статус по его пунктам не сверялся.

## Принципы выполнения

1. **Один этап = одна логически завершённая поставка**. Не начинать следующий этап, пока критерии приёмки текущего не выполнены.
2. **Проверять состояние перед следующим этапом**: всё ли из SPEC, относящееся к этапу, реализовано.
3. **Не выходить за рамки этапа**: если задача относится к более позднему этапу — оставить TODO-комментарий в коде и продолжить.
4. **При расхождении между этим документом и SPEC** — следовать SPEC и подсветить расхождение.
5. Общие правила см. в `CONTEXT.md`.
