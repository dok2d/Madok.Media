import { writable, get } from 'svelte/store';
import type { Track } from '../api/types';

// Player state shared across the app. The persistent <audio> element lives in
// Player.svelte (stage 08 wires real playback); stage 07 provides the store.

export interface PlayerState {
  queue: Track[];
  index: number; // -1 = nothing loaded
  playing: boolean;
  positionSeconds: number;
  durationSeconds: number;
  volume: number;
}

export const player = writable<PlayerState>({
  queue: [],
  index: -1,
  playing: false,
  positionSeconds: 0,
  durationSeconds: 0,
  volume: 1,
});

export function currentTrack(): Track | null {
  const s = get(player);
  return s.index >= 0 && s.index < s.queue.length ? s.queue[s.index] : null;
}

export function playQueue(tracks: Track[], start = 0): void {
  player.update((s) => ({ ...s, queue: tracks, index: start, playing: true, positionSeconds: 0 }));
}

export function togglePlay(): void {
  player.update((s) => ({ ...s, playing: !s.playing }));
}

export function next(): void {
  player.update((s) => (s.index < s.queue.length - 1 ? { ...s, index: s.index + 1, positionSeconds: 0 } : s));
}

export function prev(): void {
  player.update((s) => (s.index > 0 ? { ...s, index: s.index - 1, positionSeconds: 0 } : s));
}
