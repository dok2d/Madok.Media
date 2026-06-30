-- The unified model has no built-in/undeletable sections — every section is
-- user-created and deletable. Remove the leftover seeded "Сериалы" built-in
-- (cascades to its containers/items/dirs, which are empty) and clear the flag so
-- nothing is treated as special.
DELETE FROM sections WHERE is_builtin = true;
ALTER TABLE sections ALTER COLUMN is_builtin SET DEFAULT false;
UPDATE sections SET is_builtin = false WHERE is_builtin = true;
