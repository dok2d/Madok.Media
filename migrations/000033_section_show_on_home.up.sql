-- Optional: surface a custom section as a row on its domain's home page.
ALTER TABLE sections ADD COLUMN IF NOT EXISTS show_on_home BOOLEAN NOT NULL DEFAULT false;
