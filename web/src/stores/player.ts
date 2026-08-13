import { writable } from 'svelte/store';

// Wave moods (kept in sync with the backend's waveMoods presets).
export type WaveMood = 'relax' | 'calm' | 'work' | 'party' | 'drive' | 'sport';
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
  // When the queue (album/playlist) ends, keep playing similar tracks (wave).
  autoPlaySimilar: boolean;
  equalizer: number[]; // 10 band gains in dB
  replayGainMode: ReplayGainMode;
  liked: boolean; // whether the active track is favorited
  // live internet-radio stream, if any; nowPlaying is the live ICY StreamTitle,
  // album/cover are server-side enrichment (library match or cached lookup)
  radio: {
    id: string;
    name: string;
    url: string;
    // Поток заведён в Web Audio граф (станция отдаёт CORS): работают EQ и
    // визуализатор. false — прямой не-CORS поток вне графа (как раньше).
    viaGraph?: boolean;
    nowPlaying?: string;
    npArtist?: string;
    npTitle?: string;
    npAlbum?: string;
    npCover?: string;
  } | null;
  // "Моя волна": endless personal radio; the queue holds only tracks the wave
  // has already played (+ the current one), the next is fetched on demand.
  wave: { mood: WaveMood; seedTrackId?: string } | null;
}

export const EQ_BANDS = [31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000];

const VOLUME_KEY = 'player.volume';
const SETTINGS_KEY = 'player.settings';

// Frontend session settings persisted to the browser (SPEC: client-side prefs).
interface PersistedSettings {
  repeatMode: RepeatMode;
  shuffleMode: boolean;
  playbackMode: PlaybackMode;
  crossfadeSeconds: number;
  // When the queue (album/playlist) ends, keep playing similar tracks (wave).
  autoPlaySimilar: boolean;
  equalizer: number[];
  replayGainMode: ReplayGainMode;
}

const settingsDefaults: PersistedSettings = {
  repeatMode: 'off',
  shuffleMode: false,
  playbackMode: 'gapless',
  crossfadeSeconds: 3,
  equalizer: new Array(EQ_BANDS.length).fill(0),
  replayGainMode: 'track',
  autoPlaySimilar: false,
};

function loadSettings(): PersistedSettings {
  try {
    const raw = localStorage.getItem(SETTINGS_KEY);
    if (!raw) return settingsDefaults;
    const s = JSON.parse(raw) as Partial<PersistedSettings>;
    return {
      ...settingsDefaults,
      ...s,
      // guard equalizer length/shape
      equalizer:
        Array.isArray(s.equalizer) && s.equalizer.length === EQ_BANDS.length
          ? s.equalizer
          : settingsDefaults.equalizer,
    };
  } catch {
    return settingsDefaults;
  }
}

const persisted = loadSettings();

export const player = writable<PlayerState>({
  queue: [],
  originalQueue: [],
  activeIndex: -1,
  position: 0,
  duration: 0,
  isPlaying: false,
  // Мусор в localStorage → NaN → masterGain(NaN)=NaN → полная тишина без
  // индикации. Валидируем и клампим.
  volume: (() => {
    const v = Number(localStorage.getItem(VOLUME_KEY) ?? '80');
    return Number.isFinite(v) ? Math.min(120, Math.max(0, v)) : 80;
  })(),
  muted: false,
  repeatMode: persisted.repeatMode,
  shuffleMode: persisted.shuffleMode,
  playbackMode: persisted.playbackMode,
  crossfadeSeconds: persisted.crossfadeSeconds,
  equalizer: persisted.equalizer,
  replayGainMode: persisted.replayGainMode,
  autoPlaySimilar: persisted.autoPlaySimilar,
  liked: false,
  radio: null,
  wave: null,
});

export function persistVolume(v: number): void {
  localStorage.setItem(VOLUME_KEY, String(v));
}

// persistSettings is called by the engine whenever a session setting changes.
export function persistSettings(s: PlayerState): void {
  const out: PersistedSettings = {
    repeatMode: s.repeatMode,
    shuffleMode: s.shuffleMode,
    playbackMode: s.playbackMode,
    crossfadeSeconds: s.crossfadeSeconds,
    equalizer: s.equalizer,
    replayGainMode: s.replayGainMode,
    autoPlaySimilar: s.autoPlaySimilar,
  };
  localStorage.setItem(SETTINGS_KEY, JSON.stringify(out));
}
