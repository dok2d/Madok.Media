-- Allow the unified video 'item' type in the resume-position table.
ALTER TABLE video_resume_positions DROP CONSTRAINT IF EXISTS video_resume_positions_media_type_check;
ALTER TABLE video_resume_positions ADD CONSTRAINT video_resume_positions_media_type_check
    CHECK (media_type IN ('movie', 'episode', 'item'));
