-- Audio tracks can belong to a custom section too (mirror of movies.section_id
-- from 000025). A track's section is resolved from the nearest assigned
-- directory, same as movies.
ALTER TABLE tracks ADD COLUMN IF NOT EXISTS section_id UUID REFERENCES sections(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_tracks_section ON tracks(section_id);
