// ReplayGain dB→linear conversion and track/album mode selection (SPEC §6/§10).

export type ReplayGainMode = 'off' | 'track' | 'album';

export function dbToLinear(db: number): number {
  return Math.pow(10, db / 20);
}

export interface RGTags {
  replaygain_track?: number | null;
  replaygain_album?: number | null;
}

// replayGainLinear returns the linear gain to apply for the given mode, falling
// back across track/album tags and to 1.0 (no change) when data is missing.
export function replayGainLinear(track: RGTags, mode: ReplayGainMode): number {
  if (mode === 'off') return 1;
  const primary = mode === 'album' ? track.replaygain_album : track.replaygain_track;
  const fallback = mode === 'album' ? track.replaygain_track : track.replaygain_album;
  const db = primary ?? fallback;
  if (db === undefined || db === null) return 1;
  return dbToLinear(db);
}
