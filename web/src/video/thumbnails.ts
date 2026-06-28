// Parse a WebVTT thumbnail track ("<sprite>#xywh=x,y,w,h" cues) for scrubbing.

export interface ThumbCue {
  start: number; // seconds
  end: number;
  url: string; // sprite url (without #xywh)
  x: number;
  y: number;
  w: number;
  h: number;
}

function parseTimestamp(ts: string): number {
  // hh:mm:ss.mmm or mm:ss.mmm
  const parts = ts.trim().split(':');
  let h = 0,
    m = 0,
    s = 0;
  if (parts.length === 3) [h, m, s] = [Number(parts[0]), Number(parts[1]), Number(parts[2])];
  else if (parts.length === 2) [m, s] = [Number(parts[0]), Number(parts[1])];
  else s = Number(parts[0]);
  return h * 3600 + m * 60 + s;
}

export function parseThumbnailVTT(text: string): ThumbCue[] {
  const lines = text.replace(/\r/g, '').split('\n');
  const cues: ThumbCue[] = [];
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (!line.includes('-->')) continue;
    const [from, to] = line.split('-->').map((x) => x.trim());
    // The payload is on the following non-empty line.
    let payload = '';
    for (let j = i + 1; j < lines.length; j++) {
      if (lines[j].trim() === '') break;
      payload = lines[j].trim();
      break;
    }
    const hashIdx = payload.indexOf('#xywh=');
    if (hashIdx === -1) continue;
    const url = payload.slice(0, hashIdx);
    const [x, y, w, h] = payload
      .slice(hashIdx + 6)
      .split(',')
      .map(Number);
    cues.push({ start: parseTimestamp(from), end: parseTimestamp(to), url, x, y, w, h });
  }
  return cues;
}

export function thumbAt(cues: ThumbCue[], time: number): ThumbCue | null {
  for (const c of cues) {
    if (time >= c.start && time < c.end) return c;
  }
  return cues.length ? cues[cues.length - 1] : null;
}
