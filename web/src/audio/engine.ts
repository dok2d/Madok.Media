// AudioEngine: Web Audio graph + dual <audio> elements for gapless/crossfade,
// ReplayGain, 10-band EQ coupled to the extended volume scale, queue control,
// likes/dislikes and Media Session integration (SPEC §10–§13, §15).
//
// Graph (per element):  source → perElementGain(RG×fade) → EQ[10] → master → out
// The EQ chain and master gain are shared; per-element gain enables crossfade
// and carries each track's ReplayGain.

import { get } from 'svelte/store';
import { api, ApiError } from '../api/client';
import type { Track } from '../api/types';
import { player, persistVolume, persistSettings, EQ_BANDS, type PlayerState, type WaveMood } from '../stores/player';
import { masterGain, computeEffectiveEq, clampVolume } from './volume';
import { replayGainLinear } from './replaygain';
import { nextIndex, prevIndex, shuffleRest, restoreOrder } from './queue';
import * as crosstab from './crosstab';
import {
  startListening,
  progressListening,
  completeListening,
  putAudioResume,
  getAudioResume,
} from '../api/history';

interface Deck {
  el: HTMLAudioElement;
  // null в plain-режиме (ТВ/встроенные браузеры без рабочего Web Audio):
  // тогда громкость/RG/кроссфейд идут через el.volume.
  src: MediaElementAudioSourceNode | null;
  gain: GainNode | null; // RG × fade
  // id трека, чей URL стоит в el.src ('' — дека пуста или ждёт play-url).
  // Стор переключается на новый трек РАНЬШЕ, чем приходит его ссылка; всё,
  // что зовёт el.play(), обязано сверяться с этим полем — иначе под новым
  // названием поднимается предыдущий трек (инцидент 2026-11-08).
  trackId: string;
}

// (1) In "gapless" mode a very short equal-base fade bridges the inherent
// latency of swapping <audio> elements, so albums recorded as a continuous mix
// play without an audible gap. The window must stay above the ~250 ms timeupdate
// cadence so the hand-off is reliably caught before the track ends.
const GAPLESS_LEAD = 0.4; // s — begin the hand-off within this of the end
const GAPLESS_MIN = 0.05; // s — floor for the micro-fade duration
// (3) Signed play-url tokens live ~10 min; an idle deck preloaded longer ago
// than this may carry an expired token (e.g. a long pause near a track's end),
// so we re-resolve the URL before relying on it.
const MAX_PREFETCH_AGE_MS = 8 * 60 * 1000;

class AudioEngine {
  private ctx: AudioContext | null = null;
  private decks: Deck[] = [];
  private eq: BiquadFilterNode[] = [];
  private master: GainNode | null = null;
  private active = 0; // index into decks
  private prefetched = -1; // queue index currently preloaded on the idle deck
  private prefetchedId = ''; // id трека на idle-деке: индекс мог остаться тем же
  // после мутации очереди (playNext/move/remove) — тогда играл бы СТАРЫЙ трек
  private prefetchedAt = 0; // ms timestamp the idle deck's src was (re)loaded
  private prefetchPending = ''; // track id whose play-url is being resolved for the idle deck
  private waveFetching = false; // wave next-pick request in flight (tail prefetch)
  private crossfading = false;
  // plain-режим: Web Audio недоступен/сломан (ТВ-браузеры) — деградация:
  // звук напрямую из <audio>, кроссфейд рампой el.volume, EQ отключён.
  private plain = false;
  private fadeTimer: ReturnType<typeof setInterval> | null = null;
  private primary: HTMLAudioElement | null = null;
  private secondary: HTMLAudioElement | null = null;
  // Радио: основной элемент ПЫТАЕМСЯ завести в Web Audio граф с CORS
  // (crossorigin=anonymous — рецепт nightride.fm/milkdrop): станции, отдающие
  // Access-Control-Allow-Origin, получают EQ и визуализатор. Станции без CORS
  // браузер режет error'ом → фолбэк на ОТДЕЛЬНЫЙ элемент вне графа
  // (MediaElementSource «не отсоздать», а не-CORS поток через граф = тишина).
  private radioEl: HTMLAudioElement | null = null; // graph-wired (CORS) attempt
  private radioSrcNode: MediaElementAudioSourceNode | null = null;
  private radioFallbackEl: HTMLAudioElement | null = null; // never in the graph
  private radioMetaTimer: ReturnType<typeof setInterval> | null = null; // ICY metadata poll
  private eventID: string | null = null; // active listening_events id
  private lastReport = 0; // ms timestamp of last 5s report
  private pendingSeek = 0; // seek target applied once metadata loads (resume)
  // Загрузка, которой принадлежит pendingSeek: onMeta применяет его ТОЛЬКО
  // если seq совпадает с текущим loadSeq, иначе seek от прошлого трека
  // перематывал бы следующий (запоздавший fetch last-position).
  private pendingSeekSeq = -1;
  private loadSeq = 0; // guards loadActive against out-of-order URL resolutions
  // Номер загрузки (loadSeq), чей play-url ещё резолвится; -1 — ничего не
  // грузится. Пока ≥ 0, play() лишь фиксирует намерение: loadActive доиграет.
  private loadingSeq = -1;
  private lastResumeQueue: Track[] | null = null; // queue ref of the last resume PUT
  private lastResumePut = 0; // ms timestamp of the last resume PUT

  // attach wires the persistent primary <audio> (from Player.svelte) plus an
  // internal secondary element. Safe to call once.
  attach(primary: HTMLAudioElement): void {
    if (this.primary) return;
    this.primary = primary;
    this.secondary = new Audio();
    this.secondary.preload = 'auto';
    primary.preload = 'auto';

    for (const el of [primary, this.secondary]) {
      el.addEventListener('timeupdate', () => this.onTimeUpdate(el));
      el.addEventListener('loadedmetadata', () => this.onMeta(el));
      el.addEventListener('ended', () => this.onEnded(el));
      // TV/embedded browsers pause the media element on backgrounding, focus
      // loss, screensaver or power-save. Nothing reversed that before (no pause
      // listener), so the store stayed "playing" while audio was dead. If the
      // ACTIVE deck is paused while we still intend to play, resume it.
      el.addEventListener('pause', () => {
        if (el !== this.activeDeck()?.el) return; // ignore the idle deck during swaps
        // Естественный конец трека тоже даёт pause (перед ended): «resume»
        // здесь перемотал бы доигранный трек на 0 и запустил заново.
        if (el.ended) return;
        const s = get(player);
        if (s.isPlaying && !s.radio) void this.resumePlayback();
      });
    }

    // Final state on tab close (SPEC §13): beacon the completion + resume.
    const flush = () => {
      const s = get(player);
      if (s.radio) return; // don't persist a live stream as a resumable queue
      if (this.eventID) {
        completeListening(this.eventID, s.position, true);
        this.eventID = null; // closed — don't PATCH/complete it again after return
      }
      if (s.queue.length > 0) putAudioResume(s.queue, s.activeIndex, s.position, true);
    };
    window.addEventListener('beforeunload', flush);
    window.addEventListener('pagehide', flush); // mobile browsers skip beforeunload
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'hidden') {
        // Hidden ≠ closed: audio keeps playing in the background, so only the
        // resume point is persisted. Completing the listening event here turned
        // every tab switch / screen lock into a truncated event — which the taste
        // profile reads as a «wave skip» — plus a second event for the same play.
        const s = get(player);
        if (!s.radio && s.queue.length > 0) putAudioResume(s.queue, s.activeIndex, s.position, true);
      } else if (crosstab.amOwner() && get(player).isPlaying && !get(player).radio) {
        // Came back to the foreground (TV wake / tab focus): the context may have
        // been suspended and the element paused — bring both back. flush() closed
        // the listening event on hide, so open a fresh one for the remainder.
        // OWNER-ONLY: in a mirror tab isPlaying reflects ANOTHER tab's playback;
        // "recovering" here would start a parallel audio stream.
        void this.resumePlayback();
        const t = currentTrack();
        // Только когда дека реально держит текущий трек: во время загрузки
        // иначе открывалось событие для трека, который ещё даже не запрошен.
        if (t && !this.eventID && this.activeDeckCurrent()) {
          startListening(t.id)
            .then((id) => (this.eventID = id))
            .catch(() => {});
        }
      }
    });

    // Watchdog (#17): if the track should be playing but isn't advancing, nudge
    // it — including the case where an external actor paused the element or
    // suspended the AudioContext (the previous version bailed on el.paused and
    // never recovered).
    let lastPos = 0;
    let stalls = 0;
    setInterval(() => {
      const el = this.activeDeck()?.el;
      const s = get(player);
      // OWNER-ONLY: a mirror tab has isPlaying mirrored from the owning tab and
      // a deck preloaded by restoreSession — "recovering" that pause was the
      // root cause of two tabs playing at once.
      // Дека не держит текущий трек (play-url ещё в пути или загрузка
      // сорвалась): el.play() здесь поднял бы ПРЕДЫДУЩИЙ трек под новым
      // названием — ждём loadActive, ничего не трогаем.
      if (
        !crosstab.amOwner() ||
        !el ||
        !s.isPlaying ||
        s.radio ||
        !this.activeDeckCurrent() ||
        el.ended ||
        el.seeking
      ) {
        lastPos = el?.currentTime ?? 0;
        stalls = 0;
        return;
      }
      if (el.paused || this.ctx?.state === 'suspended') {
        void this.resumePlayback(); // externally paused / context suspended → recover
        lastPos = el.currentTime;
        return;
      }
      if (el.readyState < 2) {
        lastPos = el.currentTime;
        return;
      }
      if (Math.abs(el.currentTime - lastPos) < 0.05) {
        stalls++;
        void el.play().catch(() => {});
        if (stalls >= 3) {
          el.currentTime = el.currentTime + 0.2;
          stalls = 0;
        }
      } else {
        stalls = 0;
      }
      lastPos = el.currentTime;
    }, 3000);
  }

  // resumePlayback re-resumes the AudioContext and the active deck when the
  // store still intends to play but the browser/TV paused/suspended us. No-op if
  // nothing is playing. play() may reject while backgrounded — the
  // visibilitychange handler retries on focus.
  private async resumePlayback(): Promise<void> {
    const s = get(player);
    if (!crosstab.amOwner() || !s.isPlaying || s.radio) return;
    const deck = this.activeDeck();
    // Не «resume», а подмена: на деке ещё предыдущий трек (идёт/сорвалась
    // загрузка) либо трек доигран — play() запустил бы не то или с нуля.
    if (!deck || !this.activeDeckCurrent() || deck.el.ended) return;
    try {
      await this.ctx?.resume();
    } catch {
      /* ignore */
    }
    // Пока ждали контекст, могла начаться новая загрузка — перепроверяем.
    if (deck !== this.activeDeck() || !this.activeDeckCurrent() || deck.el.ended) return;
    try {
      await deck.el.play();
    } catch {
      /* needs a gesture / still backgrounded */
    }
  }

  // ── Cross-tab coordination (see crosstab.ts) ────────────────────────
  // Ownership follows the gesture. TRANSPORT actions (play/pause/next/seek/…)
  // are NEVER forwarded between tabs: a transport command executing in two
  // places is exactly how audio ends up playing from both. Instead, a
  // transport action in a non-owner tab ADOPTS playback locally first
  // (adoptIfRemote) — the mirrored queue/position become local, the previous
  // owner goes quiet on takeover — and then runs as a plain local action.
  // Forwarding remains only for data-ish mutations (queue edits, likes,
  // volume/EQ/modes) that can never start audio on their own.
  private forwardIfRemote(cmd: string, args: unknown[]): boolean {
    if (!crosstab.hasRemoteOwner()) return false;
    crosstab.sendCommand(cmd, args);
    return true;
  }

  // adoptIfRemote pulls playback into THIS tab (paused, at the mirrored
  // position). Returns true when an adoption happened. Radio state is adopted
  // without rebuilding the live element — play() rebuilds it on demand.
  private async adoptIfRemote(): Promise<boolean> {
    if (!crosstab.hasRemoteOwner()) return false;
    const s = get(player);
    crosstab.claimOwnership();
    player.update((x) => ({ ...x, isPlaying: false }));
    if (!s.radio && s.queue.length > 0) {
      this.pendingSeek = s.position || 0;
      await this.loadActive(false);
    }
    return true;
  }

  // Only the data commands that forwardIfRemote actually sends may run on the
  // owner tab — an allowlist, not a denylist: every other method (transport,
  // loaders, restoreSession, …) stays unreachable through the channel, so a
  // stray/echoed message can never start audio on a second tab.
  private static remoteAllow = new Set([
    'appendToQueue', 'changeVolume', 'clearQueue', 'cycleRepeat', 'dislike', 'like',
    'moveInQueue', 'playNextInQueue', 'removeAt', 'setAutoPlaySimilar',
    'setCrossfadeSeconds', 'setEq', 'setEqBand', 'setPlaybackMode', 'setRepeat',
    'setReplayGainMode', 'setVolume', 'stopWave', 'toggleMute', 'toggleShuffle',
  ]);

  // applyCommand runs a forwarded data command on the owning tab.
  applyCommand(cmd: string, args: unknown[]): void {
    if (!AudioEngine.remoteAllow.has(cmd)) return;
    const fn = (this as unknown as Record<string, (...a: unknown[]) => unknown>)[cmd];
    if (typeof fn === 'function') void fn.apply(this, args);
  }

  // quietStop silences this tab WITHOUT going through pause() — pause() would
  // forward to the new owner (we just lost ownership) and pause it right back.
  private quietStop(): void {
    this.cancelCrossfade();
    // Drop the local play-intent NOW: the watchdog checks isPlaying, and the
    // new owner's first state broadcast is up to 400 ms away.
    player.update((x) => ({ ...x, isPlaying: false }));
    this.activeDeck()?.el.pause();
    this.idleDeck()?.el.pause();
    this.radioEl?.pause();
    this.radioFallbackEl?.pause();
    if (this.eventID) {
      completeListening(this.eventID, get(player).position);
      this.eventID = null;
    }
  }

  // playHere pulls the sound into THIS tab and continues from the mirrored
  // position (the hint button next to «в другой вкладке»).
  async playHere(): Promise<void> {
    await this.adoptIfRemote();
    await this.play();
  }

  // applyRemoteState mirrors the owner's state into this tab's store. A
  // non-owner drives no audio, so this only updates the UI. Broadcasting is
  // guarded to the owner, so setting the store here can't echo.
  applyRemoteState(state: unknown): void {
    if (!state || typeof state !== 'object') return;
    const st = state as PlayerState & { __noqueue?: boolean };
    if (st.__noqueue) {
      // Position-only tick: the leader omitted the unchanged queue to keep the
      // 400 ms broadcasts small; keep the follower's mirrored copy.
      player.update((cur) => {
        const merged = { ...st, queue: cur.queue, originalQueue: cur.originalQueue };
        delete (merged as { __noqueue?: boolean }).__noqueue;
        return merged as PlayerState;
      });
    } else {
      player.set(st as PlayerState);
    }
  }

  // initCrosstab wires the channel and, while this tab owns the audio,
  // broadcasts state changes (throttled). Synchronous — no election window.
  initCrosstab(): void {
    let latest: PlayerState | null = null;
    let lastSent = 0;
    let pending: ReturnType<typeof setTimeout> | null = null;
    let sentQueue: Track[] | null = null;
    let sentOrig: Track[] | null = null;
    const flush = () => {
      lastSent = Date.now();
      pending = null;
      if (!latest) return;
      if (latest.queue === sentQueue && latest.originalQueue === sentOrig) {
        // Queue unchanged since the last broadcast: send a light position tick.
        crosstab.broadcastState({ ...latest, queue: [], originalQueue: [], __noqueue: true });
      } else {
        sentQueue = latest.queue;
        sentOrig = latest.originalQueue;
        crosstab.broadcastState(latest);
      }
    };
    crosstab.init({
      applyCommand: (cmd, args) => this.applyCommand(cmd, args),
      applyState: (s) => this.applyRemoteState(s),
      getSnapshot: () => get(player),
      onTakenOver: () => this.quietStop(),
      onOwnerGone: () => {
        // The owning tab left: prep a paused local resume from the mirrored
        // queue/position. Nothing auto-plays (autoplay needs a gesture).
        const st = get(player);
        if (st.queue.length > 0 && !st.radio) {
          this.pendingSeek = st.position || 0;
          player.update((x) => ({ ...x, isPlaying: false }));
          void this.loadActive(false);
        }
      },
    });
    // The owner mirrors every store change to the other tabs, throttled so the
    // ~4/s position ticks don't flood the channel (queue can be large).
    player.subscribe((s) => {
      if (!crosstab.amOwner()) return;
      latest = s;
      const now = Date.now();
      if (now - lastSent >= 400) flush();
      else if (!pending) pending = setTimeout(flush, 400 - (now - lastSent));
    });
  }

  // restoreSession reloads the last queue + position without autoplaying.
  // Skipped when another tab already owns live playback (its welcome snapshot
  // mirrors here instead); a late welcome simply overwrites the restored state.
  async restoreSession(): Promise<void> {
    if (crosstab.hasRemoteOwner()) return;
    try {
      const r = await getAudioResume();
      if (!r.queue || r.queue.length === 0) return;
      // Пользователь мог запустить трек, пока грузился resume (медленный
      // бэкенд): не затираем начатое воспроизведение вчерашней сессией.
      const cur = get(player);
      if (cur.queue.length > 0 || cur.isPlaying || cur.radio || cur.wave) return;
      this.pendingSeek = r.position_seconds || 0;
      player.update((s) => ({
        ...s,
        queue: r.queue,
        originalQueue: r.queue,
        activeIndex: r.active_index >= 0 && r.active_index < r.queue.length ? r.active_index : 0,
      }));
      await this.loadActive(false);
    } catch {
      /* no saved session */
    }
  }

  // ensureGraph lazily builds the Web Audio graph after the first user gesture.
  private ensureGraph(): void {
    if (this.ctx || this.plain || !this.primary || !this.secondary) return;
    try {
    const Ctx =
      window.AudioContext ||
      (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext;
    if (!Ctx) throw new Error('AudioContext is not supported');
    this.ctx = new Ctx();
    // TV/embedded browsers suspend the context on idle/background; audio is
    // routed through it, so a suspended context = silence. Re-resume whenever it
    // drops while we still intend to play.
    this.ctx.onstatechange = () => {
      const st = this.ctx?.state as string; // 'interrupted' is Safari-only, outside the TS type
      if ((st === 'suspended' || st === 'interrupted') && crosstab.amOwner() && get(player).isPlaying) {
        void this.resumePlayback();
      }
    };
    this.master = this.ctx.createGain();

    // EQ chain.
    this.eq = EQ_BANDS.map((freq) => {
      const f = this.ctx!.createBiquadFilter();
      f.type = 'peaking';
      f.frequency.value = freq;
      f.Q.value = 1.4;
      f.gain.value = 0;
      return f;
    });
    for (let i = 0; i < this.eq.length - 1; i++) this.eq[i].connect(this.eq[i + 1]);
    this.eq[this.eq.length - 1].connect(this.master);
    // Safety limiter before the destination: ReplayGain can legitimately boost
    // quiet tracks above unity (positive dB tags) and the EQ adds up to +12 dB —
    // without a ceiling that hard-clips at the DAC. A compressor configured as
    // a brickwall limiter (-1 dB, 20:1, instant attack) keeps the loudness
    // leveling audible while making clipping inaudible.
    const limiter = this.ctx.createDynamicsCompressor();
    limiter.threshold.value = -1;
    limiter.knee.value = 0;
    limiter.ratio.value = 20;
    limiter.attack.value = 0.001;
    limiter.release.value = 0.1;
    this.master.connect(limiter);
    limiter.connect(this.ctx.destination);

    for (const el of [this.primary, this.secondary]) {
      const src = this.ctx.createMediaElementSource(el);
      const gain = this.ctx.createGain();
      src.connect(gain);
      gain.connect(this.eq[0]);
      this.decks.push({ el, src, gain, trackId: '' });
    }
    this.applyVolume(get(player).volume);
    this.applyEq(get(player).equalizer, get(player).volume);
    } catch (e) {
      // ТВ/встроенный браузер без (рабочего) Web Audio: играем напрямую из
      // <audio>-элементов. Кроссфейд остаётся (рампа громкости элементов),
      // EQ и визуализатор недоступны.
      console.warn('Web Audio недоступен — plain-режим (без EQ, кроссфейд по el.volume)', e);
      this.ctx = null;
      this.master = null;
      this.eq = [];
      this.plain = true;
      if (!this.decks.length) {
        this.decks = [
          { el: this.primary, src: null, gain: null, trackId: '' },
          { el: this.secondary, src: null, gain: null, trackId: '' },
        ];
      }
      this.plainDeckVolume(this.activeDeck(), 1);
    }
  }

  // Громкость деки в plain-режиме: мастер × ReplayGain × fade, с клампом
  // (el.volume не бывает > 1 — RG-буст сверх единицы недостижим без графа).
  private plainDeckVolume(deck: Deck, fade: number): void {
    const s = get(player);
    const t = s.queue[s.activeIndex];
    const rg = t ? replayGainLinear(t, s.replayGainMode) : 1;
    const base = s.muted ? 0 : masterGain(s.volume);
    deck.el.volume = Math.min(1, Math.max(0, base * rg * fade));
  }

  // Кроссфейд без Web Audio: линейная рампа громкостей обоих элементов.
  private startPlainFade(cf: number, rgNew: number): void {
    const act = this.activeDeck();
    const idle = this.idleDeck();
    const actStart = act.el.volume;
    const steps = Math.max(1, Math.round((cf * 1000) / 60));
    let i = 0;
    if (this.fadeTimer) clearInterval(this.fadeTimer);
    this.fadeTimer = setInterval(() => {
      i++;
      const p = Math.min(1, i / steps);
      const s = get(player);
      const base = s.muted ? 0 : masterGain(s.volume);
      act.el.volume = Math.min(1, Math.max(0, actStart * (1 - p)));
      idle.el.volume = Math.min(1, Math.max(0, base * rgNew * p));
      if (p >= 1 && this.fadeTimer) {
        clearInterval(this.fadeTimer);
        this.fadeTimer = null;
      }
    }, 60);
  }

  /** true — Web Audio недоступен (ТВ/встроенный браузер): EQ не работает. */
  audioGraphUnavailable(): boolean {
    return this.plain;
  }

  private activeDeck(): Deck {
    return this.decks[this.active];
  }
  private idleDeck(): Deck {
    return this.decks[1 - this.active];
  }
  // activeDeckCurrent — на активной деке стоит именно текущий трек стора.
  // false в окне между сменой activeIndex и приходом play-url (и после
  // сорвавшейся загрузки): тогда el.play() на деке = предыдущий трек.
  private activeDeckCurrent(): boolean {
    const d = this.activeDeck();
    const t = currentTrack();
    return !!d && !!t && d.trackId === t.id;
  }

  // ── Visualizer tap ────────────────────────────────────────────────
  // createVisTap returns a dedicated GainNode fed from the master bus (post-EQ,
  // post-limiter) for the MilkDrop visualizer to analyse. Null when the Web
  // Audio graph isn't built yet (nothing played) or in a mirror tab (no local
  // audio). Callers MUST releaseVisTap() on teardown.
  createVisTap(): { ctx: AudioContext; node: AudioNode } | null {
    if (!this.ctx || !this.master) return null;
    const tap = this.ctx.createGain();
    this.master.connect(tap);
    return { ctx: this.ctx, node: tap };
  }
  releaseVisTap(node: AudioNode): void {
    try {
      this.master?.disconnect(node);
      node.disconnect();
    } catch {
      /* already gone */
    }
  }

  // ── Public actions ────────────────────────────────────────────────

  async playQueue(tracks: Track[], start = 0): Promise<void> {
    crosstab.claimOwnership(); // starting playback always claims THIS tab
    this.stopRadio();
    player.update((s) => ({
      ...s,
      queue: tracks,
      originalQueue: tracks,
      activeIndex: start,
      shuffleMode: false,
      radio: null,
      wave: null,
    }));
    await this.loadActive(true);
  }

  // ── "Моя волна" ────────────────────────────────────────────────────
  // Endless personal radio: the server picks one track at a time from the
  // user's affinity profile + mood; the queue only ever contains tracks the
  // wave has already played plus the current one.
  async playWave(mood: WaveMood): Promise<void> {
    crosstab.claimOwnership();
    this.stopRadio();
    player.update((s) => ({
      ...s,
      queue: [],
      originalQueue: [],
      activeIndex: -1,
      shuffleMode: false,
      radio: null,
      wave: { mood },
    }));
    const t = await this.fetchWaveNext(null, 0);
    if (!t) return;
    player.update((s) => ({ ...s, queue: [t], originalQueue: [t], activeIndex: 0 }));
    await this.loadActive(true);
  }

  // playWaveFromTrack starts a SEEDED wave: picks flow by similarity to the
  // chosen track (genre / similar artists / BPM era), with the seed's own
  // artist deliberately de-emphasised. The seed itself is NOT replayed — the
  // user just heard it; the wave opens straight with a similar pick.
  async playWaveFromTrack(t: Track): Promise<void> {
    crosstab.claimOwnership();
    this.stopRadio();
    player.update((s) => ({
      ...s,
      queue: [],
      originalQueue: [],
      activeIndex: -1,
      shuffleMode: false,
      radio: null,
      wave: { mood: 'work', seedTrackId: t.id },
    }));
    const first = await this.fetchWaveNext(t, 1); // full-listen lean toward the seed
    if (!first) return;
    player.update((s) => ({ ...s, queue: [first], originalQueue: [first], activeIndex: 0 }));
    await this.loadActive(true);
  }

  stopWave(): void {
    if (this.forwardIfRemote('stopWave', [])) return;
    player.update((s) => ({ ...s, wave: null }));
  }

  // fetchWaveNext asks the server for the next wave track, reporting how much
  // of the previous one was actually listened to (skip feedback).
  private async fetchWaveNext(last: Track | null, completion: number): Promise<Track | null> {
    const s = get(player);
    if (!s.wave) return null;
    try {
      const res = await api.post<{ track: Track | null }>('/wave/next', {
        mood: s.wave.mood,
        seed_track_id: s.wave.seedTrackId ?? '',
        last_track_id: last?.id ?? '',
        last_completion: completion,
        exclude: s.queue.map((t) => t.id).slice(-500),
      });
      return res.track ?? null;
    } catch {
      return null;
    }
  }

  // waveAdvance appends the freshly picked track and moves onto it.
  private async waveAdvance(completion: number): Promise<void> {
    const cur = currentTrack();
    const next = await this.fetchWaveNext(cur, completion);
    if (!next) {
      this.pause();
      return;
    }
    player.update((st) => ({
      ...st,
      queue: [...st.queue, next],
      originalQueue: [...st.originalQueue, next],
      activeIndex: st.queue.length,
    }));
    await this.loadActive(true);
  }

  // startSimilarFlow switches into wave mode after an album/playlist ends.
  // The wave is SEEDED by the last played track (similar-to-this scoring) —
  // much closer to «продолжать похожее» than the old BPM→mood guess, which
  // stays only as the fallback mood for an empty queue.
  private async startSimilarFlow(): Promise<void> {
    const s = get(player);
    const last = s.queue[s.queue.length - 1] ?? null;
    const bpm = last?.bpm ?? null;
    const mood: WaveMood = bpm == null ? 'work' : bpm < 100 ? 'calm' : bpm < 125 ? 'work' : 'drive';
    player.update((st) => ({ ...st, wave: { mood, seedTrackId: last?.id } }));
    await this.waveAdvance(1);
  }

  // waveCompletion measures how much of the current track was heard (0..1).
  private waveCompletion(): number {
    const s = get(player);
    if (!s.duration || s.duration <= 0) return 0;
    return Math.max(0, Math.min(1, s.position / s.duration));
  }

  // playRadio streams a live internet-radio station. It plays through a dedicated
  // <audio> element that is NOT wired into the Web Audio graph: cross-origin
  // streams without CORS would otherwise be "tainted" and output silence through
  // a MediaElementSource. No duration, history, prefetch or resume.
  async playRadio(id: string, name: string, url: string): Promise<void> {
    crosstab.claimOwnership();
    if (this.eventID) {
      completeListening(this.eventID, get(player).position);
      this.eventID = null;
    }
    // Stop any queue playback on the decks. cancelCrossfade — иначе idle-дека
    // (входящий трек с растущим гейном) продолжала играть параллельно с
    // эфиром весь остаток окна кроссфейда.
    this.cancelCrossfade();
    this.activeDeck()?.el.pause();
    this.idleDeck()?.el.pause();
    if (this.eventID) this.eventID = null;
    // И ОБА радио-элемента: смена станции перезаписывает src только одному из
    // них — второй (граф/фолбэк) иначе продолжает эфир параллельно.
    for (const el of [this.radioEl, this.radioFallbackEl]) {
      if (el) {
        el.pause();
        el.removeAttribute('src');
      }
    }

    const synthetic: Track = {
      id: 'radio:' + url,
      title: name,
      artist_name: 'Радио',
    } as Track;
    // Попытка граф-пути возможна только при рабочем Web Audio.
    this.ensureGraph();
    const graphOK = !!this.ctx && !this.plain;
    player.update((s) => ({
      ...s,
      queue: [synthetic],
      originalQueue: [synthetic],
      activeIndex: 0,
      position: 0,
      duration: 0,
      liked: false,
      radio: { id, name, url, viaGraph: graphOK },
    }));
    this.startRadioMeta(id);
    this.updateMediaSession(synthetic);

    if (!graphOK) {
      this.playRadioFallback(url);
      return;
    }

    if (!this.radioEl) {
      this.radioEl = new Audio();
      this.radioEl.preload = 'none';
      this.radioEl.crossOrigin = 'anonymous'; // до src — иначе загрузка без CORS
      this.radioEl.addEventListener('playing', () =>
        player.update((s) => ({ ...s, isPlaying: true })),
      );
      this.radioEl.addEventListener('pause', () => player.update((s) => ({ ...s, isPlaying: false })));
      // Станция не отдала CORS-заголовки (или поток умер): фолбэк на прямой
      // не-CORS путь вне графа — визуализатор гаснет, звук остаётся.
      this.radioEl.addEventListener('error', () => this.radioGraphFailed());
    }
    if (this.ctx && !this.radioSrcNode) {
      // Ровно один раз на элемент (повторный вызов кидает исключение).
      this.radioSrcNode = this.ctx.createMediaElementSource(this.radioEl);
      const gain = this.ctx.createGain();
      this.radioSrcNode.connect(gain);
      gain.connect(this.eq[0]); // как деки: EQ → master → лимитер → визуализатор
    }
    this.applyRadioVolume();
    this.radioEl.src = url;
    await this.ctx?.resume().catch(() => {}); // suspended context = тишина
    try {
      await this.radioEl.play();
      player.update((s) => ({ ...s, isPlaying: true }));
    } catch (e) {
      // NotAllowedError = нет жеста (ждём, как раньше); остальное — не-CORS/сеть.
      if ((e as DOMException)?.name !== 'NotAllowedError') this.radioGraphFailed();
    }
  }

  // radioGraphFailed: CORS-попытка не удалась — тот же URL напрямую, вне графа.
  private radioGraphFailed(): void {
    const s = get(player);
    if (!s.radio || !s.radio.viaGraph) return; // уже на фолбэке / радио выключено
    player.update((st) => ({ ...st, radio: st.radio ? { ...st.radio, viaGraph: false } : null }));
    if (this.radioEl) {
      this.radioEl.pause();
      this.radioEl.removeAttribute('src');
    }
    this.playRadioFallback(s.radio.url);
  }

  private playRadioFallback(url: string): void {
    if (!this.radioFallbackEl) {
      this.radioFallbackEl = new Audio();
      this.radioFallbackEl.preload = 'none';
      this.radioFallbackEl.addEventListener('playing', () =>
        player.update((s) => ({ ...s, isPlaying: true })),
      );
      this.radioFallbackEl.addEventListener('pause', () =>
        player.update((s) => ({ ...s, isPlaying: false })),
      );
      // Второй сбой — честный стоп, без пинг-понга ретраев.
      this.radioFallbackEl.addEventListener('error', () =>
        player.update((s) => ({ ...s, isPlaying: false })),
      );
    }
    this.applyRadioVolume();
    this.radioFallbackEl.src = url;
    void this.radioFallbackEl.play().then(
      () => player.update((s) => ({ ...s, isPlaying: true })),
      () => {
        /* autoplay blocked until a gesture */
      },
    );
  }

  private applyRadioVolume(): void {
    const s = get(player);
    const v = s.muted ? 0 : Math.max(0, Math.min(1, s.volume / 100));
    // Граф-путь: громкостью/мьютом рулит мастер-гейн (как у треков), элементу — 1.
    if (this.radioEl) this.radioEl.volume = s.radio?.viaGraph ? 1 : v;
    if (this.radioFallbackEl) this.radioFallbackEl.volume = v;
  }

  // startRadioMeta polls the station's live ICY StreamTitle ("Artist - Track")
  // and reflects it in player.radio.nowPlaying. Stations without metadata simply
  // never populate it. Updates the Media Session so the OS shows the song too.
  private startRadioMeta(id: string): void {
    this.stopRadioMeta();
    const poll = async () => {
      try {
        const np = await api.get<{
          now_playing: string;
          artist?: string;
          title?: string;
          album?: string;
          cover_url?: string;
        }>(`/radio/${id}/now-playing`);
        const r = get(player).radio;
        if (!r || r.id !== id) return; // station changed / stopped mid-flight
        if ((r.nowPlaying ?? '') !== np.now_playing) {
          player.update((s) =>
            s.radio
              ? {
                  ...s,
                  radio: {
                    ...s.radio,
                    nowPlaying: np.now_playing,
                    npArtist: np.artist,
                    npTitle: np.title,
                    npAlbum: np.album,
                    npCover: np.cover_url,
                  },
                }
              : s,
          );
          this.updateMediaSession(
            {
              id: 'radio:' + r.url,
              title: np.title || np.now_playing || r.name,
              artist_name: np.artist || r.name,
              album_title: np.album ?? '',
            } as Track,
            np.cover_url,
          );
        }
      } catch {
        /* transient stream/network error — keep the last title */
      }
    };
    void poll();
    this.radioMetaTimer = setInterval(poll, 15000);
  }
  private stopRadioMeta(): void {
    if (this.radioMetaTimer) {
      clearInterval(this.radioMetaTimer);
      this.radioMetaTimer = null;
    }
  }

  // stopRadio tears down radio playback when switching back to the queue.
  private stopRadio(): void {
    this.stopRadioMeta();
    for (const el of [this.radioEl, this.radioFallbackEl]) {
      if (el) {
        el.pause();
        el.removeAttribute('src');
      }
    }
    if (get(player).radio) player.update((s) => ({ ...s, radio: null }));
  }

  async appendToQueue(tracks: Track[]): Promise<void> {
    if (this.forwardIfRemote('appendToQueue', [tracks])) return;
    player.update((s) => ({
      ...s,
      queue: [...s.queue, ...tracks],
      originalQueue: [...s.originalQueue, ...tracks],
    }));
  }

  async playNextInQueue(track: Track): Promise<void> {
    if (this.forwardIfRemote('playNextInQueue', [track])) return;
    player.update((s) => {
      const q = [...s.queue];
      q.splice(s.activeIndex + 1, 0, track);
      return { ...s, queue: q };
    });
  }

  clearQueue(): void {
    if (this.forwardIfRemote('clearQueue', [])) return;
    this.pause();
    player.update((s) => ({ ...s, queue: [], originalQueue: [], activeIndex: -1, isPlaying: false }));
  }

  // removeAt drops one track from the queue, keeping the active track stable.
  async removeAt(i: number): Promise<void> {
    if (this.forwardIfRemote('removeAt', [i])) return;
    const s = get(player);
    if (i < 0 || i >= s.queue.length) return;
    const removed = s.queue[i];
    const newQueue = s.queue.filter((_, idx) => idx !== i);
    if (newQueue.length === 0) {
      this.clearQueue();
      return;
    }
    let newIndex = s.activeIndex;
    if (i < s.activeIndex) newIndex = s.activeIndex - 1;
    else if (i === s.activeIndex) newIndex = Math.min(s.activeIndex, newQueue.length - 1);
    player.update((st) => ({
      ...st,
      queue: newQueue,
      originalQueue: st.originalQueue.filter((x) => x.id !== removed.id),
      activeIndex: newIndex,
    }));
    // active removed → load replacement, но НЕ навязываем воспроизведение,
    // если плеер стоял на паузе (чистка очереди не должна начинать играть).
    if (i === s.activeIndex) await this.loadActive(s.isPlaying);
  }

  async setActiveIndex(i: number): Promise<void> {
    crosstab.claimOwnership(); // clicking a queue row starts playback HERE
    const s = get(player);
    if (i < 0 || i >= s.queue.length) return;
    player.update((st) => ({ ...st, activeIndex: i }));
    await this.loadActive(true);
  }

  // moveInQueue reorders the queue (manual drag), keeping activeIndex pointing at
  // the same track so playback isn't interrupted.
  moveInQueue(from: number, to: number): void {
    if (this.forwardIfRemote('moveInQueue', [from, to])) return;
    player.update((s) => {
      if (from < 0 || from >= s.queue.length || to < 0 || to >= s.queue.length || from === to) return s;
      const q = [...s.queue];
      const [item] = q.splice(from, 1);
      q.splice(to, 0, item);
      let a = s.activeIndex;
      if (a === from) a = to;
      else {
        if (from < a) a -= 1;
        if (to <= a) a += 1;
      }
      return { ...s, queue: q, activeIndex: a };
    });
  }

  async togglePlay(): Promise<void> {
    const wasPlaying = get(player).isPlaying;
    if (await this.adoptIfRemote()) {
      // Adoption lands paused with everything silenced. Mirrored "playing" +
      // toggle = the user meant PAUSE — done. Mirrored "paused" = play here.
      if (!wasPlaying) await this.play();
      return;
    }
    if (wasPlaying) this.pause();
    else await this.play();
  }

  async play(): Promise<void> {
    await this.adoptIfRemote();
    crosstab.claimOwnership(); // resuming locally makes this tab the owner
    if (get(player).radio) {
      const r = get(player).radio!;
      const el = r.viaGraph ? this.radioEl : this.radioFallbackEl;
      if (!el || !el.src) {
        // Leader takeover mirrored a radio state without a live element — rebuild.
        await this.playRadio(r.id, r.name, r.url);
        return;
      }
      if (r.viaGraph) await this.ctx?.resume(); // suspended context = тишина
      try {
        await el.play();
        player.update((s) => ({ ...s, isPlaying: true }));
      } catch {
        /* gesture required */
      }
      return;
    }
    this.ensureGraph();
    await this.ctx?.resume();
    if (get(player).activeIndex < 0 && get(player).queue.length > 0) {
      player.update((s) => ({ ...s, activeIndex: 0 }));
      await this.loadActive(false);
    }
    if (!currentTrack() || !this.activeDeck()) return;
    if (!this.activeDeckCurrent()) {
      // На деке не текущий трек: play-url ещё в пути или загрузка сорвалась.
      // el.play() поднял бы предыдущий трек под новым названием. Фиксируем
      // намерение — loadActive по готовности сам вызовет play(); если
      // загрузки нет, запускаем её заново.
      player.update((s) => ({ ...s, isPlaying: true }));
      if (this.loadingSeq < 0) await this.loadActive(true);
      return;
    }
    try {
      await this.activeDeck().el.play();
      player.update((s) => ({ ...s, isPlaying: true }));
      // Begin a listening event lazily on first playback of the current track.
      const t = currentTrack();
      if (t && !this.eventID) {
        try {
          this.eventID = await startListening(t.id, get(player).wave ? 'wave' : '');
        } catch {
          /* history is best-effort */
        }
      }
    } catch {
      /* autoplay blocked until a gesture */
    }
  }

  pause(): void {
    if (crosstab.hasRemoteOwner()) {
      // Silence everywhere: adopt (which lands paused) — no command is sent.
      void this.adoptIfRemote();
      return;
    }
    if (get(player).radio) {
      this.radioEl?.pause();
      this.radioFallbackEl?.pause();
      player.update((s) => ({ ...s, isPlaying: false }));
      return;
    }
    this.cancelCrossfade();
    this.activeDeck()?.el.pause();
    player.update((s) => ({ ...s, isPlaying: false }));
  }

  seek(seconds: number): void {
    if (crosstab.hasRemoteOwner()) {
      const wasPlaying = get(player).isPlaying;
      void this.adoptIfRemote().then(async () => {
        const d = this.activeDeck();
        if (d) d.el.currentTime = Math.max(0, seconds);
        if (wasPlaying) await this.play();
      });
      return;
    }
    this.cancelCrossfade(); // seeking away from the tail aborts the hand-off
    const d = this.activeDeck();
    if (!d) return;
    if (!this.activeDeckCurrent()) {
      // Трек ещё грузится, на деке предыдущий — мотать его бессмысленно.
      // Запоминаем позицию для этой загрузки: onMeta применит её.
      if (this.loadingSeq >= 0) {
        this.pendingSeek = Math.max(0, seconds);
        this.pendingSeekSeq = this.loadingSeq;
      }
      return;
    }
    d.el.currentTime = Math.max(0, seconds);
  }

  seekBy(delta: number): void {
    if (crosstab.hasRemoteOwner()) {
      this.seek(Math.max(0, get(player).position + delta));
      return;
    }
    const d = this.activeDeck();
    if (!d) return;
    const base = this.activeDeckCurrent() ? d.el.currentTime : get(player).position;
    this.seek(base + delta);
  }

  async next(): Promise<void> {
    await this.adoptIfRemote(); // sound follows the tab the user acts in
    const s = get(player);
    // Wave: past the last played track there is no queue — ask the server.
    if (s.wave && s.activeIndex >= s.queue.length - 1) {
      await this.waveAdvance(this.waveCompletion());
      return;
    }
    const i = nextIndex(s.activeIndex, s.queue.length, s.repeatMode === 'track' ? 'queue' : s.repeatMode);
    if (i < 0) {
      // Album/playlist finished. Optionally flow into the wave seeded by the
      // last track (mood inferred from its BPM) instead of stopping.
      if (s.autoPlaySimilar && !s.radio) {
        await this.startSimilarFlow();
        return;
      }
      this.pause();
      return;
    }
    player.update((st) => ({ ...st, activeIndex: i }));
    await this.loadActive(true);
  }

  async previous(): Promise<void> {
    await this.adoptIfRemote();
    const s = get(player);
    // Restart current track if more than 3s in.
    if (this.activeDeckCurrent() && this.activeDeck().el.currentTime > 3) {
      this.seek(0);
      return;
    }
    const i = prevIndex(s.activeIndex, s.queue.length, s.repeatMode);
    player.update((st) => ({ ...st, activeIndex: i }));
    await this.loadActive(true);
  }

  setVolume(v: number): void {
    if (this.forwardIfRemote('setVolume', [v])) return;
    const vol = clampVolume(v);
    player.update((s) => ({ ...s, volume: vol, muted: false }));
    persistVolume(vol);
    this.applyVolume(vol);
    this.applyEq(get(player).equalizer, vol);
    this.applyRadioVolume();
  }

  changeVolume(delta: number): void {
    if (this.forwardIfRemote('changeVolume', [delta])) return;
    this.setVolume(get(player).volume + delta);
  }

  toggleMute(): void {
    if (this.forwardIfRemote('toggleMute', [])) return;
    player.update((st) => ({ ...st, muted: !st.muted }));
    this.applyVolume(get(player).volume);
    this.applyRadioVolume();
  }

  setEqBand(index: number, db: number): void {
    if (this.forwardIfRemote('setEqBand', [index, db])) return;
    player.update((s) => {
      const eq = [...s.equalizer];
      eq[index] = db;
      return { ...s, equalizer: eq };
    });
    this.applyEq(get(player).equalizer, get(player).volume);
    persistSettings(get(player));
  }

  // setEq replaces all band gains at once (used by EQ presets).
  setEq(bands: number[]): void {
    if (this.forwardIfRemote('setEq', [bands])) return;
    const eq = EQ_BANDS.map((_, i) => bands[i] ?? 0);
    player.update((s) => ({ ...s, equalizer: eq }));
    this.applyEq(eq, get(player).volume);
    persistSettings(get(player));
  }

  setReplayGainMode(mode: PlayerState['replayGainMode']): void {
    if (this.forwardIfRemote('setReplayGainMode', [mode])) return;
    player.update((s) => ({ ...s, replayGainMode: mode }));
    this.applyReplayGain();
    persistSettings(get(player));
  }

  setAutoPlaySimilar(on: boolean): void {
    if (this.forwardIfRemote('setAutoPlaySimilar', [on])) return;
    player.update((s) => ({ ...s, autoPlaySimilar: on }));
    persistSettings(get(player));
  }

  setPlaybackMode(mode: PlayerState['playbackMode']): void {
    if (this.forwardIfRemote('setPlaybackMode', [mode])) return;
    player.update((s) => ({ ...s, playbackMode: mode }));
    persistSettings(get(player));
  }

  setCrossfadeSeconds(sec: number): void {
    if (this.forwardIfRemote('setCrossfadeSeconds', [sec])) return;
    const v = Math.max(1, Math.min(12, Math.round(sec)));
    player.update((s) => ({ ...s, crossfadeSeconds: v }));
    persistSettings(get(player));
  }

  cycleRepeat(): void {
    if (this.forwardIfRemote('cycleRepeat', [])) return;
    player.update((s) => ({
      ...s,
      repeatMode: s.repeatMode === 'off' ? 'track' : s.repeatMode === 'track' ? 'queue' : 'off',
    }));
    persistSettings(get(player));
  }

  setRepeat(mode: PlayerState['repeatMode']): void {
    if (this.forwardIfRemote('setRepeat', [mode])) return;
    player.update((s) => ({ ...s, repeatMode: mode }));
    persistSettings(get(player));
  }

  toggleShuffle(): void {
    if (this.forwardIfRemote('toggleShuffle', [])) return;
    const s = get(player);
    if (!s.shuffleMode) {
      const shuffled = shuffleRest(s.queue, s.activeIndex, Math.random);
      player.update((st) => ({ ...st, shuffleMode: true, queue: shuffled }));
    } else {
      const activeId = s.queue[s.activeIndex]?.id ?? null;
      const { queue, index } = restoreOrder(s.originalQueue, activeId);
      player.update((st) => ({
        ...st,
        shuffleMode: false,
        queue,
        activeIndex: index >= 0 ? index : st.activeIndex,
      }));
    }
    persistSettings(get(player));
  }

  async like(): Promise<void> {
    if (this.forwardIfRemote('like', [])) return;
    const t = currentTrack();
    if (!t) return;
    await api.post(`/favorites/tracks/${t.id}`);
    player.update((s) => ({ ...s, liked: true }));
  }

  // dislike — scenario A: remove from queue and advance.
  async dislike(): Promise<void> {
    if (this.forwardIfRemote('dislike', [])) return;
    const s = get(player);
    const t = s.queue[s.activeIndex];
    if (!t) return;
    await api.post(`/dislikes/tracks/${t.id}`);
    if (s.wave) {
      // Wave: a dislike is the strongest skip signal; drop the track from the
      // session and pull a replacement pick.
      const disliked = t;
      player.update((st) => ({
        ...st,
        queue: st.queue.filter((x) => x.id !== disliked.id),
        originalQueue: st.originalQueue.filter((x) => x.id !== disliked.id),
        activeIndex: Math.max(0, st.queue.filter((x) => x.id !== disliked.id).length - 1),
        liked: false,
      }));
      const next = await this.fetchWaveNext(disliked, 0);
      if (!next) {
        this.pause();
        return;
      }
      player.update((st) => ({
        ...st,
        queue: [...st.queue, next],
        originalQueue: [...st.originalQueue, next],
        activeIndex: st.queue.length,
      }));
      await this.loadActive(true);
      return;
    }
    const newQueue = s.queue.filter((_, i) => i !== s.activeIndex);
    if (newQueue.length === 0) {
      this.clearQueue();
      return;
    }
    const newIndex = Math.min(s.activeIndex, newQueue.length - 1);
    player.update((st) => ({
      ...st,
      queue: newQueue,
      originalQueue: st.originalQueue.filter((x) => x.id !== t.id),
      activeIndex: newIndex,
      liked: false,
    }));
    await this.loadActive(true);
  }

  // ── Internals ─────────────────────────────────────────────────────

  // cancelCrossfade aborts a crossfade in progress: silences the incoming idle
  // deck and restores the active deck's ReplayGain, so pause/seek/next during
  // the window never leaves two decks audible or the active deck ramped to 0.
  private cancelCrossfade(): void {
    if (!this.crossfading) return;
    this.crossfading = false;
    const idle = this.idleDeck();
    idle?.el.pause();
    if (!this.ctx) {
      // plain: остановить рампу, заглушить входящую деку, вернуть активной
      // её штатную громкость (мастер × RG).
      if (this.fadeTimer) {
        clearInterval(this.fadeTimer);
        this.fadeTimer = null;
      }
      if (idle) idle.el.volume = 0;
      const pact = this.activeDeck();
      if (pact) this.plainDeckVolume(pact, 1);
      return;
    }
    const now = this.ctx.currentTime;
    if (idle?.gain) {
      idle.gain.gain.cancelScheduledValues(now);
      idle.gain.gain.value = 0;
    }
    const act = this.activeDeck();
    if (act?.gain) {
      act.gain.gain.cancelScheduledValues(now);
      const s = get(player);
      const t = s.queue[s.activeIndex];
      act.gain.gain.value = t ? replayGainLinear(t, s.replayGainMode) : 1;
    }
  }

  private async loadActive(autoplay: boolean): Promise<void> {
    // Finalize the previous track's listening event before switching.
    if (this.eventID) {
      completeListening(this.eventID, get(player).position);
      this.eventID = null;
    }
    this.ensureGraph();
    this.cancelCrossfade(); // manual jump during a hand-off: silence the idle deck
    this.idleDeck()?.el.pause();
    const t = currentTrack();
    const deck = this.activeDeck();
    if (!t || !deck) return;
    const my = ++this.loadSeq;
    this.loadingSeq = my;
    // Стор уже показывает новый трек, а дека держит предыдущий, пока не придёт
    // play-url (на плохой сети — минуты). Снимаем с деки id и гасим её:
    // play()/resumePlayback()/watchdog видят несоответствие и не поднимают
    // старый звук под новым названием (инцидент 2026-11-08).
    deck.trackId = '';
    deck.el.pause();
    // isPlaying здесь — намерение: UI и сторожа ориентируются на него, а
    // loadActive по готовности вызовет play(); пауза во время загрузки снимает.
    if (autoplay) player.update((s) => ({ ...s, isPlaying: true }));
    player.update((s) => ({ ...s, position: 0, duration: t.duration_seconds ?? 0 }));
    // pendingSeek, выставленный перед этим вызовом (adopt/restore), принадлежит
    // ИМЕННО этой загрузке; чужой (устаревший) сбрасываем.
    if (this.pendingSeek > 0) this.pendingSeekSeq = my;
    else this.pendingSeekSeq = -1;
    const url = await this.resolveURLRetrying(t.id, my);
    // A newer load started while we awaited the URL (rapid next/prev): drop this
    // one, otherwise the late response would put the WRONG track on the deck.
    if (my !== this.loadSeq) return;
    if (url === null || currentTrack()?.id !== t.id) {
      this.loadingSeq = -1;
      if (url === null) {
        // Ссылку не получили (сеть/сервер): честная пауза на ПОКАЗАННОМ треке —
        // дека пуста, предыдущий трек не вернётся; «play» повторит загрузку.
        console.warn('play-url недоступен, трек поставлен на паузу', t.id);
        player.update((s) => ({ ...s, isPlaying: false }));
      }
      return;
    }
    deck.el.src = url;
    deck.el.load();
    deck.trackId = t.id;
    this.loadingSeq = -1;
    this.applyReplayGain();
    this.updateMediaSession(t);
    this.refreshLiked(t.id);
    this.prefetched = -1;
    this.lastResumeQueue = null; // force the next resume PUT to carry the new index
    // Long tracks (audiobooks / podcast episodes) auto-resume where the user
    // left off — the per-track position comes from listening history.
    const dur = t.duration_seconds ?? 0;
    if (dur > 600 && this.pendingSeek === 0) {
      try {
        const r = await api.get<{ position_seconds: number }>(`/tracks/${t.id}/last-position`);
        if (my !== this.loadSeq) return; // superseded while fetching
        const pos = r.position_seconds ?? 0;
        if (pos > 60 && pos < dur - 30) {
          this.pendingSeek = pos;
          this.pendingSeekSeq = my;
          // Метаданные могли прийти ДО этого ответа — тогда onMeta уже
          // отработал и seek через событие не применится; ставим сразу.
          if (deck.el.readyState >= 1 && this.activeDeck() === deck) {
            deck.el.currentTime = pos;
            this.pendingSeek = 0;
            this.pendingSeekSeq = -1;
          }
        }
      } catch {
        /* best-effort */
      }
    }
    // Намерение могло смениться за время загрузки (пауза → не играем; play
    // во время загрузки → играем, даже если autoplay был false).
    if (get(player).isPlaying) await this.play();
  }

  // resolveURLRetrying — play-url с повтором при сбоях сети/5xx (три попытки,
  // 1.5 и 3 с паузы); 4xx (трек удалён, нет прав, 401) не повторяем. null —
  // не получилось либо загрузка my уже вытеснена более новой.
  private async resolveURLRetrying(trackID: string, my: number): Promise<string | null> {
    for (let attempt = 0; ; attempt++) {
      try {
        return await this.resolveURL(trackID);
      } catch (e) {
        const permanent = e instanceof ApiError && e.status >= 400 && e.status < 500;
        if (permanent || attempt >= 2 || my !== this.loadSeq) return null;
        await new Promise((r) => setTimeout(r, 1500 * (attempt + 1)));
        if (my !== this.loadSeq) return null;
      }
    }
  }

  private async resolveURL(trackID: string): Promise<string> {
    const res = await api.get<{ url: string }>(`/audio/play-url/${trackID}`);
    return res.url;
  }

  private applyVolume(v: number): void {
    // Muted state lives in the same gain so a graph built while muted is silent.
    if (this.master) {
      this.master.gain.value = get(player).muted ? 0 : masterGain(v);
    } else if (this.plain && this.decks.length && !this.crossfading) {
      this.plainDeckVolume(this.activeDeck(), 1);
    }
  }

  private applyEq(userEq: number[], v: number): void {
    if (!this.eq.length) return;
    const eff = computeEffectiveEq(userEq, v);
    this.eq.forEach((f, i) => (f.gain.value = eff[i] ?? 0));
  }

  private applyReplayGain(): void {
    const s = get(player);
    const t = s.queue[s.activeIndex];
    const lin = t ? replayGainLinear(t, s.replayGainMode) : 1;
    const d = this.activeDeck();
    if (d?.gain) d.gain.gain.value = lin;
    else if (d && this.plain && !this.crossfading) this.plainDeckVolume(d, 1);
  }

  private onMeta(el: HTMLAudioElement): void {
    if (el !== this.activeDeck()?.el) return;
    player.update((s) => ({ ...s, duration: el.duration || 0 }));
    if (this.pendingSeek > 0) {
      // Применяем только «свой» seek (той же загрузки); иначе — устарел,
      // просто снимаем, чтобы не мотать этот трек чужой позицией.
      if (this.pendingSeekSeq === this.loadSeq) {
        el.currentTime = this.pendingSeek;
      }
      this.pendingSeek = 0;
      this.pendingSeekSeq = -1;
    }
  }

  private onTimeUpdate(el: HTMLAudioElement): void {
    if (!crosstab.amOwner()) return; // mirror tabs drive no audio; ignore stray events
    if (el !== this.activeDeck()?.el) return;
    // Дека с предыдущим треком во время загрузки нового: её тики не должны
    // двигать позицию, резюм и префетч нового.
    if (!this.activeDeckCurrent()) return;
    const pos = el.currentTime;
    player.update((s) => ({ ...s, position: pos }));
    if (get(player).radio) return; // live stream: no prefetch/history/resume
    this.maybePrefetch(pos, el.duration);

    // Every ~5s: report progress; persist resume state less eagerly — the PUT
    // carries the whole queue (can be thousands of tracks), so send it only when
    // the queue actually changed, else at a relaxed 15s cadence for position.
    // Exact position is still flushed on hide/unload.
    const nowMs = Date.now();
    if (nowMs - this.lastReport >= 5000) {
      this.lastReport = nowMs;
      const s = get(player);
      if (this.eventID) progressListening(this.eventID, pos);
      if (
        s.queue.length > 0 &&
        (s.queue !== this.lastResumeQueue || nowMs - this.lastResumePut >= 15000)
      ) {
        this.lastResumeQueue = s.queue;
        this.lastResumePut = nowMs;
        putAudioResume(s.queue, s.activeIndex, pos);
      }
    }
  }

  private upcomingIndex(s: PlayerState): number {
    return nextIndex(s.activeIndex, s.queue.length, s.repeatMode === 'track' ? 'off' : s.repeatMode);
  }

  private maybePrefetch(pos: number, duration: number): void {
    if (!duration || isNaN(duration)) return;
    const s = get(player);
    if (s.repeatMode === 'track') return;
    const remaining = duration - pos;
    const lead = s.playbackMode === 'crossfade' ? s.crossfadeSeconds + 5 : 10;
    if (remaining > lead) return;

    // Wave tail: the next pick is NOT in the queue yet (it used to be fetched
    // only in onEnded). Without this branch upcomingIndex() pointed at queue[0]
    // under repeat=all — the engine crossfaded into an old track and then
    // waveAdvance cut it off with the real pick; under repeat=off there was no
    // crossfade at all. Fetch the pick now and append it (activeIndex stays):
    // the normal prefetch/crossfade/swap machinery below picks it up on the
    // next timeupdate tick, and onEnded's wave branch remains a fallback for a
    // fetch that doesn't make it in time.
    if (s.wave && s.activeIndex >= s.queue.length - 1) {
      if (!this.waveFetching) {
        this.waveFetching = true;
        void this.fetchWaveNext(s.queue[s.activeIndex] ?? null, this.waveCompletion()).then((t) => {
          this.waveFetching = false;
          if (!t) return;
          const st = get(player);
          if (!st.wave || st.activeIndex < st.queue.length - 1) return; // skipped/stopped meanwhile
          player.update((x) => ({
            ...x,
            queue: [...x.queue, t],
            originalQueue: [...x.originalQueue, t],
          }));
        });
      }
      return;
    }

    const upcoming = this.upcomingIndex(s);
    if (upcoming < 0) return;

    // (1/3) Preload the next track onto the idle deck. Re-resolve when the slot
    // holds a different track, or when the prefetched URL is old enough that its
    // signed token may have expired (a long pause near the end of a track). Give
    // the deck a tick to begin buffering before we attempt the hand-off below.
    const stale = Date.now() - this.prefetchedAt > MAX_PREFETCH_AGE_MS;
    const upcomingId = s.queue[upcoming].id;
    // Ре-резолв не только при смене ИНДЕКСА, но и когда по тому же индексу
    // теперь ДРУГОЙ трек (очередь мутировала) или токен протух.
    if (upcoming !== this.prefetched || upcomingId !== this.prefetchedId || stale) {
      if (this.prefetchPending === upcomingId) return; // resolve already in flight
      // Bookkeeping is committed only once the URL resolved AND the idle deck
      // really holds this track. Committing first left prefetched/prefetchedId
      // pointing at a deck that still had the previous track when the resolve
      // failed or was slow — onEnded then swapped to the wrong audio.
      this.prefetched = -1;
      this.prefetchedId = '';
      this.prefetchPending = upcomingId;
      this.resolveURL(upcomingId)
        .then((url) => {
          if (this.prefetchPending !== upcomingId) return;
          this.prefetchPending = '';
          // Пока резолвили — очередь могла снова измениться: кладём на деку,
          // только если этот трек всё ещё следующий.
          const now = get(player);
          const idx = this.upcomingIndex(now);
          if (now.queue[idx]?.id !== upcomingId) return;
          const idle = this.idleDeck();
          idle.el.src = url;
          idle.el.load();
          idle.trackId = upcomingId;
          this.prefetched = idx;
          this.prefetchedId = upcomingId;
          this.prefetchedAt = Date.now();
        })
        .catch(() => {
          if (this.prefetchPending === upcomingId) this.prefetchPending = '';
          // onEnded falls back to a plain load of the next track.
        });
      return;
    }

    // (2) Only hand off / crossfade once the incoming deck has buffered enough to
    // play without stuttering; otherwise defer to a later tick. If it never gets
    // ready in time, onEnded's plain swap is the graceful fallback.
    const idle = this.idleDeck();
    if (this.crossfading || idle.el.readyState < 3 /* HAVE_FUTURE_DATA */) return;

    if (s.playbackMode === 'crossfade' && remaining <= s.crossfadeSeconds) {
      this.startCrossfade(upcoming, s, s.crossfadeSeconds);
    } else if (s.playbackMode === 'gapless' && remaining <= GAPLESS_LEAD) {
      // (1) Fade across exactly the remaining tail so the next track reaches full
      // gain right at the boundary — a ~0.1–0.4 s bridge that is inaudible on a
      // continuous mix yet removes the element-swap gap.
      this.startCrossfade(upcoming, s, Math.max(GAPLESS_MIN, remaining));
    }
  }

  private startCrossfade(upcoming: number, s: PlayerState, cf: number): void {
    // Idle-дека держит трек с prefetchedId; если по этому индексу теперь
    // другой трек (очередь мутировала в окне префетча) — не начинаем
    // кроссфейд со «старым» звуком, ждём повторный prefetch на следующем тике.
    if (s.queue[upcoming]?.id !== this.prefetchedId) return;
    if (!this.ctx) {
      if (!this.plain) return;
      // plain-режим: та же механика двух дек, рампа — по el.volume.
      this.crossfading = true;
      const pidle = this.idleDeck();
      pidle.el.currentTime = 0;
      void pidle.el.play();
      this.startPlainFade(cf, replayGainLinear(s.queue[upcoming], s.replayGainMode));
      return;
    }
    this.crossfading = true;
    const now = this.ctx.currentTime;
    const idle = this.idleDeck();
    const act = this.activeDeck();
    const rgNew = replayGainLinear(s.queue[upcoming], s.replayGainMode);

    idle.el.currentTime = 0;
    void idle.el.play();
    // Equal-base linear ramps (SPEC §5).
    idle.gain!.gain.cancelScheduledValues(now);
    idle.gain!.gain.setValueAtTime(0, now);
    idle.gain!.gain.linearRampToValueAtTime(rgNew, now + cf);
    act.gain!.gain.cancelScheduledValues(now);
    act.gain!.gain.setValueAtTime(act.gain!.gain.value, now);
    act.gain!.gain.linearRampToValueAtTime(0, now + cf);
  }

  private onEnded(el: HTMLAudioElement): void {
    if (!crosstab.amOwner()) return;
    if (el !== this.activeDeck()?.el) return;
    if (!this.activeDeckCurrent()) return; // дека со старым треком — стор уже ушёл дальше
    const s = get(player);
    if (s.repeatMode === 'track') {
      this.seek(0);
      void this.play();
      return;
    }
    // Wave at the tail: fetch the next pick (full listen = completion 1).
    if (s.wave && s.activeIndex >= s.queue.length - 1) {
      void this.waveAdvance(1);
      return;
    }
    // Gapless / crossfade: if the idle deck already holds the next track, swap
    // to it without a gap; otherwise fall back to a normal load. Swap ТОЛЬКО
    // если на idle-деке действительно нужный трек (prefetchedId) — иначе
    // очередь мутировала и swap отдал бы старый трек при новом activeIndex.
    if (
      this.prefetched >= 0 &&
      this.prefetched < s.queue.length &&
      s.queue[this.prefetched]?.id === this.prefetchedId
    ) {
      this.swapToIdle(this.prefetched);
      return;
    }
    void this.next();
  }

  // swapToIdle promotes the prefetched idle deck to active without reloading.
  private swapToIdle(index: number): void {
    // Rotate history: the outgoing track's event completes here, the incoming
    // track opens its own — otherwise gapless albums scrobble as one long track.
    if (this.eventID) {
      completeListening(this.eventID, get(player).position);
      this.eventID = null;
    }
    const old = this.activeDeck();
    old.el.pause();
    this.active = 1 - this.active;
    this.crossfading = false;
    this.prefetched = -1;

    const deck = this.activeDeck();
    player.update((st) => ({ ...st, activeIndex: index, position: 0 }));
    // Ensure full gain on the now-active deck (crossfade may have ramped it).
    const t = currentTrack();
    if (deck?.gain && this.ctx) {
      deck.gain.gain.cancelScheduledValues(this.ctx.currentTime);
      deck.gain.gain.value = t ? replayGainLinear(t, get(player).replayGainMode) : 1;
    }
    // Reset the old deck's gain for future reuse.
    if (old?.gain && this.ctx) {
      old.gain.gain.cancelScheduledValues(this.ctx.currentTime);
      old.gain.gain.value = 0;
    }
    // plain: рампа завершена/прервана — штатная громкость новой активной деки.
    if (this.plain) {
      if (this.fadeTimer) {
        clearInterval(this.fadeTimer);
        this.fadeTimer = null;
      }
      if (deck) this.plainDeckVolume(deck, 1);
      if (old) old.el.volume = 0;
    }
    if (deck && deck.el.paused) void deck.el.play();
    player.update((st) => ({ ...st, isPlaying: true, duration: deck?.el.duration || 0 }));
    if (t) {
      this.updateMediaSession(t);
      void this.refreshLiked(t.id);
      startListening(t.id, get(player).wave ? 'wave' : '')
        .then((id) => (this.eventID = id))
        .catch(() => {});
    }
  }

  private async refreshLiked(trackID: string): Promise<void> {
    // Single-row existence check — this runs on every track change, and pulling
    // the favorites list here was both wasteful and wrong past 200 favorites.
    try {
      const res = await api.get<{ liked: boolean }>(`/favorites/tracks/${trackID}`);
      // Only apply if the track is still the active one (slow response guard).
      const cur = currentTrack();
      if (cur && cur.id === trackID) player.update((s) => ({ ...s, liked: res.liked }));
    } catch {
      /* ignore */
    }
  }

  private updateMediaSession(t: Track, artworkURL?: string): void {
    if (!('mediaSession' in navigator)) return;
    const src = artworkURL || (t.album_id ? `/api/v1/covers/${t.album_id}?size=512` : '');
    const artwork = src ? [{ src, sizes: '512x512', type: 'image/jpeg' }] : [];
    navigator.mediaSession.metadata = new MediaMetadata({
      title: t.title,
      artist: t.artist_name ?? '',
      album: t.album_title ?? '',
      artwork,
    });
    const ms = navigator.mediaSession;
    ms.setActionHandler('play', () => void this.play());
    ms.setActionHandler('pause', () => this.pause());
    ms.setActionHandler('previoustrack', () => void this.previous());
    ms.setActionHandler('nexttrack', () => void this.next());
    ms.setActionHandler('seekbackward', () => this.seekBy(-10));
    ms.setActionHandler('seekforward', () => this.seekBy(10));
    ms.setActionHandler('seekto', (d) => {
      if (d.seekTime != null) this.seek(d.seekTime);
    });
  }
}

export const engine = new AudioEngine();

export function currentTrack(): Track | null {
  const s = get(player);
  return s.activeIndex >= 0 && s.activeIndex < s.queue.length ? s.queue[s.activeIndex] : null;
}

// Convenience bound actions for components.
export const playQueue = (t: Track[], start = 0) => engine.playQueue(t, start);
export const togglePlay = () => engine.togglePlay();
export const next = () => engine.next();
export const prev = () => engine.previous();
