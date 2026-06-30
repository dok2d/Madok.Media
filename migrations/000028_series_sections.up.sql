-- Series can belong to a custom "series"-type section (e.g. Аниме vs Сериалы),
-- resolved from the section assigned to the folder its episodes live in.
-- NULL means the series is shown in the default built-in "Сериалы" section.
ALTER TABLE series ADD COLUMN IF NOT EXISTS section_id UUID REFERENCES sections(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_series_section ON series(section_id);
