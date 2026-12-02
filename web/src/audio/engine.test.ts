// Регрессия на инцидент 2026-11-08: стор уже показывал следующий трек, а его
// play-url завис в сети — и любой el.play() (пользовательский play, возврат во
// вкладку, pause-слушатель, watchdog) поднимал ПРЕДЫДУЩИЙ трек под новым
// названием, а событие прослушивания открывалось для трека, которого на деке
// не было. Деки здесь — jsdom-элементы с заглушками play/pause/load.
import { describe, it, expect, vi, beforeAll, beforeEach } from 'vitest';
import { get } from 'svelte/store';

const h = vi.hoisted(() => ({
  // порядок побочных эффектов: play:<id>, start:<id>
  calls: [] as string[],
  playUrl: null as null | ((id: string) => Promise<{ url: string }>),
}));

vi.mock('../api/client', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../api/client')>();
  return {
    ...mod,
    api: {
      ...mod.api,
      get: vi.fn((path: string) => {
        const m = /^\/audio\/play-url\/(.+)$/.exec(path);
        if (m) return h.playUrl!(m[1]);
        if (path.startsWith('/favorites/')) return Promise.resolve({ liked: false });
        return Promise.resolve({});
      }),
      post: vi.fn(() => Promise.resolve({})),
      patch: vi.fn(() => Promise.resolve({})),
    },
  };
});

vi.mock('../api/history', () => ({
  startListening: vi.fn((id: string) => {
    h.calls.push('start:' + id);
    return Promise.resolve('ev-' + id);
  }),
  progressListening: vi.fn(),
  completeListening: vi.fn(),
  putAudioResume: vi.fn(),
  getAudioResume: vi.fn(() => Promise.resolve({ queue: [], active_index: -1, position_seconds: 0 })),
}));

import { engine } from './engine';
import { player } from '../stores/player';
import { ApiError } from '../api/client';
import { completeListening } from '../api/history';
import type { Track } from '../api/types';

const A: Track = { id: 'A', title: 'Internet Friends', duration_seconds: 300 };
const B: Track = { id: 'B', title: 'Troubleshoot', duration_seconds: 240 };

function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const tail = (u: string) => u.slice(u.lastIndexOf('/') + 1);
const tick = () => new Promise((r) => setTimeout(r, 0));
const streamURL = (id: string) => `/api/v1/audio/stream/${id}`;

let primary: HTMLAudioElement;
let pauseSpy: ReturnType<typeof vi.fn>;
let ended = false;

beforeAll(() => {
  vi.spyOn(console, 'warn').mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, 'play').mockImplementation(function (this: HTMLMediaElement) {
    h.calls.push('play:' + tail(this.src));
    return Promise.resolve();
  });
  pauseSpy = vi.fn();
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(pauseSpy);
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  primary = document.createElement('audio');
  Object.defineProperty(primary, 'ended', { get: () => ended, configurable: true });
  engine.attach(primary); // Web Audio в jsdom нет → plain-режим, деки = элементы
});

beforeEach(() => {
  h.calls.length = 0;
  pauseSpy.mockClear();
  ended = false;
  vi.useRealTimers();
});

describe('engine: дека с предыдущим треком во время загрузки следующего', () => {
  it('не поднимает предыдущий трек, пока play-url следующего в пути', async () => {
    const urls = { A: deferred<{ url: string }>(), B: deferred<{ url: string }>() };
    h.playUrl = (id) => urls[id as 'A' | 'B'].promise;
    urls.A.resolve({ url: streamURL('A') });
    await engine.playQueue([A, B], 0);
    expect(tail(primary.src)).toBe('A');
    expect(h.calls).toEqual(['play:A', 'start:A']);
    h.calls.length = 0;
    pauseSpy.mockClear();

    // Конец трека / «следующий»: стор уходит на B, а ссылка B висит (обрыв сети).
    const nextP = engine.next();
    await tick();
    const s = get(player);
    expect(s.activeIndex).toBe(1);
    expect(s.isPlaying).toBe(true); // намерение играть сохраняется
    expect(s.position).toBe(0);
    expect(tail(primary.src)).toBe('A'); // на деке по-прежнему A…
    expect(pauseSpy).toHaveBeenCalled(); // …но она остановлена сразу
    expect(completeListening).toHaveBeenCalledWith('ev-A', expect.any(Number));

    // Все пути к el.play(): pause-событие, возврат во вкладку, явный play().
    primary.dispatchEvent(new Event('pause'));
    document.dispatchEvent(new Event('visibilitychange'));
    await engine.play();
    await tick();
    expect(h.calls).toEqual([]); // ни play() по старой деке, ни события для B
    expect(get(player).isPlaying).toBe(true);

    // Сеть вернулась: на деке B, играет B, событие открыто ПОСЛЕ смены src.
    urls.B.resolve({ url: streamURL('B') });
    await nextP;
    await tick();
    expect(tail(primary.src)).toBe('B');
    expect(h.calls).toEqual(['play:B', 'start:B']);
  });

  it('pause при естественном конце трека не перезапускает его с нуля', async () => {
    // Дека держит текущий трек (B после предыдущего теста), он доигран.
    ended = true;
    player.update((s) => ({ ...s, isPlaying: true }));
    primary.dispatchEvent(new Event('pause'));
    document.dispatchEvent(new Event('visibilitychange'));
    await tick();
    expect(h.calls).toEqual([]);
  });

  it('пауза во время загрузки отменяет автозапуск', async () => {
    const d = deferred<{ url: string }>();
    h.playUrl = () => d.promise;
    const p = engine.playQueue([A, B], 1);
    await tick();
    expect(get(player).isPlaying).toBe(true);
    engine.pause(); // пользователь передумал, пока ссылка в пути
    d.resolve({ url: streamURL('B') });
    await p;
    await tick();
    expect(tail(primary.src)).toBe('B'); // трек загружен…
    expect(get(player).isPlaying).toBe(false);
    expect(h.calls).toEqual([]); // …но не запущен
  });

  it('при сбое play-url повторяет запрос, затем честно встаёт на паузу; play() грузит заново', async () => {
    vi.useFakeTimers();
    let attempts = 0;
    h.playUrl = () => {
      attempts++;
      return Promise.reject(new ApiError(502, 'error', 'bad gateway'));
    };
    const p = engine.playQueue([A, B], 0);
    await vi.advanceTimersByTimeAsync(0);
    expect(attempts).toBe(1);
    expect(get(player).isPlaying).toBe(true);
    await vi.advanceTimersByTimeAsync(1500);
    expect(attempts).toBe(2);
    await vi.advanceTimersByTimeAsync(3000);
    expect(attempts).toBe(3);
    await p;
    expect(get(player).isPlaying).toBe(false);
    expect(h.calls).toEqual([]); // предыдущий трек (B на деке) не поднимали

    // Сеть ожила: play() пользователя грузит ПОКАЗАННЫЙ трек, а не старый.
    h.playUrl = (id) => Promise.resolve({ url: streamURL(id) });
    await engine.play();
    await vi.advanceTimersByTimeAsync(0);
    expect(tail(primary.src)).toBe('A');
    expect(h.calls).toEqual(['play:A', 'start:A']);
    expect(get(player).isPlaying).toBe(true);
  });

  it('4xx не повторяет: трека нет — пауза сразу, без запросов по кругу', async () => {
    let attempts = 0;
    h.playUrl = () => {
      attempts++;
      return Promise.reject(new ApiError(404, 'not_found', 'gone'));
    };
    await engine.playQueue([B], 0);
    expect(attempts).toBe(1);
    expect(get(player).isPlaying).toBe(false);
    expect(h.calls).toEqual([]);
  });
});
