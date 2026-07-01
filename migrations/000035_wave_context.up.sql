-- "Моя волна": listening events may carry the 'wave' context type.
ALTER TABLE listening_events DROP CONSTRAINT IF EXISTS listening_events_context_type_check;
ALTER TABLE listening_events ADD CONSTRAINT listening_events_context_type_check
  CHECK (context_type IN ('playlist','album','artist','shuffle','search','smart','recommend','wave'));
