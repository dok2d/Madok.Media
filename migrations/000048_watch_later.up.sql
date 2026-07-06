-- «Смотреть позже»: пользовательский список фильмов (video_item) и сериалов
-- (video_container). Ровно одна из ссылок заполнена; каскад чистит записи
-- при удалении контента.
CREATE TABLE IF NOT EXISTS watch_later (
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    item_id      UUID REFERENCES video_item(id) ON DELETE CASCADE,
    container_id UUID REFERENCES video_container(id) ON DELETE CASCADE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(item_id, container_id) = 1)
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_watch_later_item ON watch_later (user_id, item_id) WHERE item_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_watch_later_container ON watch_later (user_id, container_id) WHERE container_id IS NOT NULL;
