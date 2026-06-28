// Pure queue ordering helpers (SPEC §4/§9): shuffle keeping the current track,
// restore original order, and next/previous index honouring the repeat mode.

export type RepeatMode = 'off' | 'track' | 'queue';

// nextIndex returns the index to play after `current`, or -1 to stop.
export function nextIndex(current: number, length: number, repeat: RepeatMode): number {
  if (length === 0) return -1;
  if (repeat === 'track') return current;
  if (current + 1 < length) return current + 1;
  return repeat === 'queue' ? 0 : -1;
}

// prevIndex returns the index to play before `current` (clamped at 0; wraps on queue repeat).
export function prevIndex(current: number, length: number, repeat: RepeatMode): number {
  if (length === 0) return -1;
  if (current - 1 >= 0) return current - 1;
  return repeat === 'queue' ? length - 1 : 0;
}

// shuffleRest returns a new queue with items [0..active] untouched and the
// remainder shuffled. rng() must return [0,1). Original order is the caller's
// responsibility to retain for restoration (see restoreOrder).
export function shuffleRest<T>(queue: T[], active: number, rng: () => number): T[] {
  const head = queue.slice(0, active + 1);
  const tail = queue.slice(active + 1);
  for (let i = tail.length - 1; i > 0; i--) {
    const j = Math.floor(rng() * (i + 1));
    [tail[i], tail[j]] = [tail[j], tail[i]];
  }
  return [...head, ...tail];
}

// restoreOrder reorders `current` back to match `original`, returning the new
// queue and the index that `activeId` now occupies.
export function restoreOrder<T extends { id: string }>(
  original: T[],
  activeId: string | null,
): { queue: T[]; index: number } {
  const index = activeId ? original.findIndex((t) => t.id === activeId) : -1;
  return { queue: [...original], index };
}
