// Shared duration formatting (was re-implemented in Player, TrackList, Queue
// and VideoPlayer with slightly different behaviors).

// fmtDuration: "3:07", "1:02:33" for hour-long media; "0:00" for empty input.
export function fmtDuration(sec?: number | null): string {
  if (!sec || isNaN(sec) || sec < 0) return '0:00';
  const s = Math.floor(sec % 60)
    .toString()
    .padStart(2, '0');
  const m = Math.floor((sec % 3600) / 60);
  const h = Math.floor(sec / 3600);
  return h > 0 ? `${h}:${m.toString().padStart(2, '0')}:${s}` : `${m}:${s}`;
}

// fmtDurationBlank: like fmtDuration but renders nothing for missing values —
// used in table columns where "0:00" would read as a real length.
export function fmtDurationBlank(sec?: number | null): string {
  if (!sec || isNaN(sec) || sec <= 0) return '';
  return fmtDuration(sec);
}
