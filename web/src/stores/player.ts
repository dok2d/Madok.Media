import { writable } from 'svelte/store';
import type { Track } from '../api/types';
import type { RepeatMode } from '../audio/queue';
import type { ReplayGainMode } from '../audio/replaygain';

export type PlaybackMode = 'normal' | 'gapless' | 'crossfade';

export interface PlayerState {
  queue: Track[];
  originalQueue: Track[]; // order before shuffle, for restoration
  activeIndex: number; // -1 = nothing loaded
  position: number; // seconds
  duration: number; // seconds
  isPlaying: boolean;
  volume: number; // extended scale [-N..100+N]
  muted: boolean;
  repeatMode: RepeatMode;
  shuffleMode: boolean;
  playbackMode: PlaybackMode;
  crossfadeSeconds: number;
  equalizer: number[]; // 10 band gains in dB
  replayGainMode: ReplayGainMode;
  liked: boolean; // whether the active track is favorited
}

export const EQ_BANDS = [31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000];

const VOLUME_KEY = 'player.volume';

export const player = writable<PlayerState>({
  queue: [],
  originalQueue: [],
  activeIndex: -1,
  position: 0,
  duration: 0,
  isPlaying: false,
  volume: Number(localStorage.getItem(VOLUME_KEY) ?? '80'),
  muted: false,
  repeatMode: 'off',
  shuffleMode: false,
  playbackMode: 'gapless',
  crossfadeSeconds: 3,
  equalizer: new Array(EQ_BANDS.length).fill(0),
  replayGainMode: 'track',
  liked: false,
});

export function persistVolume(v: number): void {
  localStorage.setItem(VOLUME_KEY, String(v));
}
