// Pure helpers for video audio-track selection and chapter navigation.

export interface AudioTrackInfo {
  index: number;
  language: string;
  codec?: string;
  is_default?: boolean;
}

export interface Chapter {
  index: number;
  start_seconds: number;
  end_seconds?: number | null;
}

// selectAudioTrack picks a track by the user's language priority, then the
// default flag, then the first track. Returns the array position (not stream
// index), or -1 when there are no tracks.
export function selectAudioTrack(tracks: AudioTrackInfo[], langPriority: string[]): number {
  if (tracks.length === 0) return -1;
  for (const lang of langPriority) {
    const i = tracks.findIndex((t) => t.language && t.language.toLowerCase().startsWith(lang.toLowerCase()));
    if (i >= 0) return i;
  }
  const def = tracks.findIndex((t) => t.is_default);
  return def >= 0 ? def : 0;
}

// nextChapterTime returns the start of the next chapter after `now`, or null.
export function nextChapterTime(chapters: Chapter[], now: number): number | null {
  const c = chapters
    .slice()
    .sort((a, b) => a.start_seconds - b.start_seconds)
    .find((ch) => ch.start_seconds > now + 0.5);
  return c ? c.start_seconds : null;
}

// prevChapterTime returns the start of the previous chapter before `now`, or null.
export function prevChapterTime(chapters: Chapter[], now: number): number | null {
  const sorted = chapters.slice().sort((a, b) => a.start_seconds - b.start_seconds);
  let result: number | null = null;
  for (const ch of sorted) {
    if (ch.start_seconds < now - 2) result = ch.start_seconds;
    else break;
  }
  return result;
}
