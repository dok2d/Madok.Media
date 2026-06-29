-- Custom content sections for the music and video areas. Admins define sections
-- (name, display template, content type, auto-advance behaviour) and assign
-- directories to them in the media tree; every video file directly under an
-- assigned directory belongs to that one section. The only built-in section is
-- "Сериалы" (Series). Music and video *home* pages still aggregate everything.
CREATE TABLE IF NOT EXISTS sections (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name          TEXT NOT NULL,
    domain        TEXT NOT NULL CHECK (domain IN ('music', 'video')),
    display_type  TEXT NOT NULL DEFAULT 'grid',     -- grid | list | tiles | table_preview
    content_type  TEXT NOT NULL DEFAULT 'generic',  -- generic | series | clips
    auto_advance  BOOLEAN NOT NULL DEFAULT false,   -- play next item when one ends
    shuffle       BOOLEAN NOT NULL DEFAULT false,   -- randomise auto-advance order
    is_builtin    BOOLEAN NOT NULL DEFAULT false,
    position      INTEGER NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Directory → section assignment. A directory maps to at most one section, so a
-- video belongs to exactly one section (resolved by nearest assigned ancestor).
CREATE TABLE IF NOT EXISTS section_dirs (
    path        TEXT PRIMARY KEY,
    section_id  UUID NOT NULL REFERENCES sections(id) ON DELETE CASCADE
);

-- Each movie/clip caches its resolved section for fast section listings.
ALTER TABLE movies ADD COLUMN IF NOT EXISTS section_id UUID REFERENCES sections(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_movies_section ON movies(section_id);

-- Seed the single built-in section.
INSERT INTO sections (name, domain, display_type, content_type, is_builtin, position)
SELECT 'Сериалы', 'video', 'grid', 'series', true, 0
WHERE NOT EXISTS (SELECT 1 FROM sections WHERE is_builtin AND content_type = 'series');
