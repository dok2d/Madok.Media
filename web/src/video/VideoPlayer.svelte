<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { clickOutside } from '../lib/clickOutside';
  import { api } from '../api/client';
  import { hotkeyContext, register } from '../stores/hotkeys';
  import { selectAudioTrack, nextChapterTime, prevChapterTime, type Chapter } from './tracks';
  import { parseThumbnailVTT, thumbAt, type ThumbCue } from './thumbnails';
  import { getVideoResume, putVideoResume, markWatched, markWatchedItem } from '../api/history';
  import { player } from '../stores/player';
  import { engine } from '../audio/engine';
  import Icon from '../lib/Icon.svelte';
  import { fmtDuration } from '../lib/format';
  import { planPlayback, type MediaInfo } from './caps';
  import { push } from 'svelte-spa-router';
  import type HlsJs from 'hls.js';

  export let mediaType: 'movie' | 'episode' | 'item';
  export let mediaId: string;
  export let title = ''; // показывается в фуллскрине вместе с контролами
  export let audioTracks: { index: number; language: string; is_default?: boolean }[] = [];
  export let langPriority: string[] = ['en'];
  // Optional sibling navigation (e.g. next/previous episode in a series).
  export let nextHref = '';
  export let prevHref = '';
  // Full runtime from the catalog metadata; lets the HLS timeline show/seek the
  // whole length even though the on-the-fly playlist is still being packaged.
  export let totalDuration = 0;

  let container: HTMLDivElement;
  let video: HTMLVideoElement;

  // Playback speed — YouTube-style discrete steps, persisted across the session.
  const SPEEDS = [0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75, 2];
  let speed = Number(localStorage.getItem('videoSpeed') || '1') || 1;
  let activeAudio = -1; // chosen audio track position in audioTracks (-1 = default)

  let rawUrl = '';
  let hlsUrl = '';
  let mode: 'raw' | 'hls' = (localStorage.getItem('videoMode') as 'raw' | 'hls') || 'raw';
  // Решение для ТЕКУЩЕГО видео (Dolby Vision, фолбэк после ошибки) — поверх
  // пользовательского режима и без записи в localStorage: раньше одна ошибка
  // raw навсегда переводила в HLS все следующие видео.
  let itemMode: 'raw' | 'hls' | null = null;
  $: effMode = itemMode ?? mode;
  let unsupported = ''; // устройство не покажет этот файл — объясняем почему
  let loadError = ''; // play-url/метаданные не загрузились — показываем, не чёрный экран
  let hls: HlsJs | null = null;

  let playing = false;
  let position = 0;
  let duration = 0;
  // When the HLS fallback re-packages from a seek point (audio switch without
  // native track support), timeOffset shifts element time → absolute timeline.
  let timeOffset = 0;
  // start playback once the (re)loaded source has metadata — set when arriving via
  // prev/next navigation (auto-advance) so the next episode plays, not pauses.
  let playOnLoad = sessionStorage.getItem('videoAutoplay') === '1';
  if (playOnLoad) sessionStorage.removeItem('videoAutoplay');
  $: absPos = position + timeOffset;
  // Prefer the catalog runtime so the bar spans the whole video in HLS.
  $: absDur = totalDuration > 0 ? totalDuration : duration + timeOffset;
  // Volume is global: the shared player store (0..100 extended scale) is the
  // single source of truth; the <video> element uses a 0..1 mapping of it.
  $: videoVol = Math.max(0, Math.min(1, $player.volume / 100));
  $: if (video) video.volume = videoVol;
  $: if (video) video.muted = $player.muted; // mute is global (bottom player panel)
  let showControls = true;
  let showSettings = false;
  let isFullscreen = false;
  let subtitleSize: 'S' | 'M' | 'L' = (localStorage.getItem('subSize') as 'S' | 'M' | 'L') || 'M';

  let subtitles: { id: string; language: string; label: string }[] = [];
  let activeSub = -1; // -1 = off
  let chapters: Chapter[] = [];
  let thumbCues: ThumbCue[] = [];
  let spriteOk = false; // the thumbnail sprite image loaded successfully
  let hover: { x: number; time: number; cue: ThumbCue | null } | null = null;

  let resumeAt = 0;
  let showResume = false;
  let lastReport = 0;
  let watchedSent = false;

  let hideTimer: ReturnType<typeof setTimeout>;
  let loadGen = 0; // invalidates in-flight loadData on item switch / unmount
  let destroyed = false;

  async function loadData() {
    const gen = ++loadGen;
    // The five metadata requests are independent — fetch them concurrently
    // instead of a serial waterfall that delays playback start.
    const [urls, subsRes, chapRes, vttText, resume] = await Promise.all([
      api.get<{ raw_url: string; hls_url: string } & MediaInfo>(`/video/play-url/${mediaType}/${mediaId}`),
      api
        .get<{ subtitles: typeof subtitles }>(`/video/subtitles/${mediaType}/${mediaId}`)
        .catch(() => ({ subtitles: [] as typeof subtitles })),
      api
        .get<{ chapters: Chapter[] }>(`/video/chapters/${mediaType}/${mediaId}`)
        .catch(() => ({ chapters: [] as Chapter[] })),
      fetch(`/api/v1/video/thumbnails/${mediaType}/${mediaId}.vtt`, { credentials: 'include' })
        .then((r) => (r.ok ? r.text() : ''))
        .catch(() => ''),
      getVideoResume(mediaType, mediaId).catch(() => 0),
    ]);
    // A newer switchItem/unmount superseded this load — drop it entirely so a
    // late attachSource can't spawn an orphan Hls instance.
    if (gen !== loadGen || destroyed) return;
    rawUrl = urls.raw_url;
    hlsUrl = urls.hls_url;
    subtitles = subsRes.subtitles ?? [];
    chapters = chapRes.chapters ?? [];
    if (vttText) {
      thumbCues = parseThumbnailVTT(vttText);
      // Verify the sprite image actually loads before we offer hover previews,
      // otherwise the preview box renders as a black rectangle (#15). The
      // server may still be BUILDING the sprite (202 for long files) — keep
      // re-probing with a cache-buster until it materialises.
      spriteOk = false;
      if (thumbCues.length) {
        const myGen = gen;
        const probeOnce = (attempt: number) => {
          if (myGen !== loadGen || destroyed || spriteOk) return;
          const probe = new Image();
          probe.onload = () => (spriteOk = probe.naturalWidth > 0);
          probe.onerror = () => {
            if (attempt < 12) setTimeout(() => probeOnce(attempt + 1), 10_000);
          };
          probe.src = thumbCues[0].url + (attempt ? `?p=${attempt}` : '');
        };
        probeOnce(0);
      }
    }
    const plan = planPlayback(urls, (m) => video.canPlayType(m));
    unsupported = plan.kind === 'unsupported' ? plan.message : '';
    itemMode = plan.kind === 'raw' || plan.kind === 'hls' ? plan.kind : null;
    if (unsupported) {
      showResume = false;
      video.removeAttribute('src');
      video.load();
      return;
    }
    resumeAt = resume;
    showResume = resumeAt > 5;
    await attachSource();
  }

  // Seamlessly switch to another item (e.g. next episode) without remounting the
  // player — keeps fullscreen and the control bar intact (#2). The parent must
  // NOT wrap this component in {#key mediaId}.
  let loadedMediaId = '';
  let switching = false; // old <video> may still emit timeupdate until re-attached
  $: if (mediaId && mediaId !== loadedMediaId && video) {
    const prev = loadedMediaId;
    loadedMediaId = mediaId;
    void switchItem(prev);
  }
  async function switchItem(prevId: string) {
    switching = true;
    // Save the OLD item's final position under the OLD id before resetting.
    if (video && prevId && position + timeOffset > 0)
      putVideoResume(mediaType, prevId, position + timeOffset);
    if (hls) {
      hls.destroy();
      hls = null;
    }
    position = 0;
    duration = 0;
    timeOffset = 0;
    watchedSent = false;
    lastReport = 0;
    resumeAt = 0;
    showResume = false;
    activeSub = -1;
    activeAudio = -1;
    spriteOk = false;
    hover = null;
    itemMode = null;
    unsupported = '';
    loadError = '';
    playOnLoad = true; // continue watching the next item automatically
    try {
      await loadData();
    } catch (e) {
      // A failed play-url (missing file, 5xx) used to leave switching=true
      // forever: no resume saves, no error, a black box.
      loadError = (e as Error).message || 'Не удалось загрузить видео';
    } finally {
      switching = false;
    }
  }

  function resumePlayback() {
    showResume = false;
    if (resumeAt > 0) video.currentTime = resumeAt;
    video.play();
  }
  function startOver() {
    showResume = false;
    resumeAt = 0;
    video.play();
  }

  function onTimeUpdate() {
    if (switching) return; // the old source's ticks must not write the new item's state
    position = video.currentTime;
    const now = Date.now();
    if (now - lastReport >= 5000) {
      lastReport = now;
      putVideoResume(mediaType, mediaId, absPos);
    }
    if (!watchedSent && absDur > 0 && absPos >= 0.9 * absDur) {
      if (mediaType === 'episode') {
        watchedSent = true;
        markWatched(mediaId);
      } else if (mediaType === 'item') {
        watchedSent = true;
        markWatchedItem(mediaId, absPos);
      }
    }
  }

  async function attachSource() {
    if (destroyed) return;
    if (hls) {
      hls.destroy();
      hls = null;
    }
    // The chosen audio track is selected server-side by re-packaging the HLS
    // stream with the matching ffmpeg -map, optionally from a start offset so the
    // position is preserved (browsers can't switch audio on raw playback).
    const streamIdx = activeAudio >= 0 ? (audioTracks[activeAudio]?.index ?? -1) : -1;
    const params = new URLSearchParams();
    if (streamIdx >= 0) params.set('a', String(streamIdx));
    if (timeOffset > 0) params.set('t', String(Math.floor(timeOffset)));
    const qs = params.toString();
    const hlsSrc = qs ? `${hlsUrl}?${qs}` : hlsUrl;
    const nativeHls = video.canPlayType('application/vnd.apple.mpegurl') !== '';
    if (effMode === 'hls' && !nativeHls) {
      const Hls = (await import('hls.js')).default;
      if (destroyed) return; // unmounted while the module loaded
      if (Hls.isSupported()) {
        // startPosition 0: a variant is packaged FROM the requested offset, so
        // element-local 0 is always the intended start. Without it hls.js
        // treats the still-growing playlist as live and joins at the live edge —
        // opening a movie someone else is already watching started mid-film.
        hls = new Hls({ startPosition: 0 });
        // Auto-recover instead of silently freezing (#17): network → reload,
        // media → recover, else rebuild the source.
        hls.on(Hls.Events.ERROR, (_e, data) => {
          if (!data.fatal || !hls) return;
          if (data.type === Hls.ErrorTypes.NETWORK_ERROR) hls.startLoad();
          else if (data.type === Hls.ErrorTypes.MEDIA_ERROR) hls.recoverMediaError();
          else void attachSource();
        });
        hls.loadSource(hlsSrc);
        hls.attachMedia(video);
        return;
      }
    }
    video.src = effMode === 'hls' ? hlsSrc : rawUrl;
  }

  function applyAudioPreference() {
    const idx = selectAudioTrack(audioTracks, langPriority);
    if (hls && idx >= 0 && idx < hls.audioTracks.length) hls.audioTrack = idx;
  }

  function togglePlay() {
    if (video.paused) video.play();
    else video.pause();
  }
  function seekBy(d: number) {
    void seekAbsolute(absPos + d);
  }
  function changeVolume(d: number) {
    engine.changeVolume(d * 100); // d on 0..1 → extended 0..100 scale
  }
  function updateDuration() {
    // hls.js sets the element duration after the level/playlist loads, so read it
    // here (durationchange) as well as on loadedmetadata; ignore live (Infinity).
    if (isFinite(video.duration) && video.duration > 0) duration = video.duration;
  }
  // Mute is global too (driven by the bottom player panel); the 'm' hotkey toggles it.
  function toggleMute() {
    engine.toggleMute();
  }

  function applySpeed() {
    if (video) video.playbackRate = speed;
  }
  function setSpeed(s: number) {
    speed = s;
    localStorage.setItem('videoSpeed', String(s));
    applySpeed();
  }
  function onSpeedChange(e: Event) {
    setSpeed(Number((e.currentTarget as HTMLSelectElement).value));
  }
  // YouTube < / > : step to the adjacent speed.
  function cycleSpeed(dir: number) {
    let i = SPEEDS.indexOf(speed);
    if (i < 0) i = SPEEDS.indexOf(1);
    setSpeed(SPEEDS[Math.max(0, Math.min(SPEEDS.length - 1, i + dir))]);
  }

  // Audio-track options: the value is the position in audioTracks (0-based).
  $: audioOptions = audioTracks.map((a, i) => ({
    pos: i,
    label: a.language ? a.language : 'дорожка ' + (i + 1),
  }));
  // Reflect the default track in the selector (display only; raw mode ignores it).
  $: if (activeAudio < 0 && audioTracks.length) {
    const d = audioTracks.findIndex((a) => a.is_default);
    activeAudio = d >= 0 ? d : 0;
  }

  // When the browser exposes switchable element audio tracks (Firefox), switch in
  // place — no reload, no position loss. Otherwise fall back to re-packaged HLS.
  function nativeAudioTracks(): { enabled: boolean }[] | null {
    const at = (video as unknown as { audioTracks?: { enabled: boolean; length: number }[] }).audioTracks;
    return at && at.length > 1 ? (at as unknown as { enabled: boolean }[]) : null;
  }
  async function selectAudio(pos: number) {
    if (pos === activeAudio) return;
    activeAudio = pos;
    const at = nativeAudioTracks();
    if (at && pos < at.length) {
      for (let k = 0; k < at.length; k++) at[k].enabled = k === pos;
      return;
    }
    if (effMode !== 'hls') {
      // raw can't switch audio — server-side HLS, but only for THIS video
      // (раньше записывалось в localStorage и залипало для всех следующих).
      itemMode = 'hls';
    }
    timeOffset = Math.floor(absPos); // re-package from here to keep the position
    playOnLoad = !video.paused;
    await attachSource();
  }
  function onAudioChange(e: Event) {
    void selectAudio(Number((e.currentTarget as HTMLSelectElement).value));
  }

  function seekToFraction(f: number) {
    if (absDur) seekAbsolute(f * absDur);
  }
  // seekAbsolute seeks on the absolute timeline; seeking before the current HLS
  // start offset re-packages from the new point.
  async function seekAbsolute(target: number) {
    target = Math.max(0, Math.min(target, absDur || target));
    const local = target - timeOffset;
    // In HLS the playlist is packaged on the fly: if the target isn't within
    // the available window, re-package from there (ffmpeg -ss) so any point is
    // seekable. The window END must come from `seekable`, not `duration`:
    // native HLS players (TVs) treat a growing EVENT playlist as ~live and
    // report duration = Infinity — the old duration check never fired, the
    // element silently CLAMPED the seek to the transcode frontier, and clicks
    // landed «между текущей позицией и курсором».
    const dur = isFinite(video.duration) ? video.duration : 0;
    const seekEnd =
      video.seekable && video.seekable.length ? video.seekable.end(video.seekable.length - 1) : dur;
    const windowEnd = Math.max(dur, seekEnd);
    if (effMode === 'hls' && (local < 0 || local > windowEnd + 0.5)) {
      timeOffset = Math.floor(target);
      playOnLoad = !video.paused;
      await attachSource();
      return;
    }
    video.currentTime = local;
  }
  function frameStep(dir: number) {
    if (video.paused) video.currentTime = Math.max(0, video.currentTime + dir / 30); // ~30fps
  }
  function goNext() {
    if (nextHref) {
      sessionStorage.setItem('videoAutoplay', '1'); // the next one should play, not pause
      push(nextHref);
    }
  }
  function goPrev() {
    if (prevHref) {
      sessionStorage.setItem('videoAutoplay', '1');
      push(prevHref);
    }
  }
  // Автопереход к следующему видео по окончании — переключаемый, состояние
  // хранится в браузере (по умолчанию включён, как и было раньше).
  let autoAdvance = localStorage.getItem('videoAutoAdvance') !== '0';
  function toggleAutoAdvance() {
    autoAdvance = !autoAdvance;
    localStorage.setItem('videoAutoAdvance', autoAdvance ? '1' : '0');
  }
  function onEnded() {
    if (autoAdvance && nextHref) goNext(); // авто-переход к следующему эпизоду
  }

  function nextChapter() {
    const t = nextChapterTime(chapters, video.currentTime);
    if (t !== null) {
      video.currentTime = t;
      return;
    }
    // Past the last chapter: a virtual mark on the final frame, so «дальше»
    // can always reach the very end of the episode.
    if (video.duration && isFinite(video.duration)) {
      video.currentTime = Math.max(0, video.duration - 0.3);
    }
  }
  function prevChapter() {
    const t = prevChapterTime(chapters, video.currentTime);
    if (t !== null) video.currentTime = t;
  }

  function selectSubtitle(i: number) {
    activeSub = i;
    const tracks = video.textTracks;
    for (let t = 0; t < tracks.length; t++) tracks[t].mode = t === i ? 'showing' : 'disabled';
  }
  function cycleSubtitle() {
    selectSubtitle(activeSub + 1 >= subtitles.length ? -1 : activeSub + 1);
  }

  async function setMode(m: 'raw' | 'hls') {
    mode = m;
    itemMode = null; // явный выбор пользователя важнее авто-решения
    localStorage.setItem('videoMode', m);
    await attachSource();
  }
  // Исходник не открылся — HLS только для этого видео (не запоминаем).
  async function fallbackToHls() {
    itemMode = 'hls';
    await attachSource();
  }

  function toggleFullscreen() {
    if (!document.fullscreenElement) container.requestFullscreen?.();
    else document.exitFullscreen?.();
  }

  function onProgressHover(e: MouseEvent) {
    const bar = e.currentTarget as HTMLElement;
    const rect = bar.getBoundingClientRect();
    const frac = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
    const time = frac * absDur; // thumbnails are on the absolute timeline
    const cue = spriteOk ? thumbAt(thumbCues, time) : null;
    hover = { x: e.clientX - rect.left, time, cue };
  }
  function onProgressLeave() {
    hover = null;
  }
  function onScrubKey(e: KeyboardEvent) {
    if (e.key === 'ArrowRight') seekBy(5);
    else if (e.key === 'ArrowLeft') seekBy(-5);
  }
  function onModeChange(e: Event) {
    void setMode((e.currentTarget as HTMLSelectElement).value as 'raw' | 'hls');
  }
  function onSubChange(e: Event) {
    selectSubtitle(Number((e.currentTarget as HTMLSelectElement).value));
  }

  function onSeekClick(e: MouseEvent) {
    const bar = e.currentTarget as HTMLElement;
    const rect = bar.getBoundingClientRect();
    void seekAbsolute(((e.clientX - rect.left) / rect.width) * absDur);
  }

  // fitAvailable measures the EXACT space this element has — from its own top
  // (whatever crumbs/headers happen to sit above on this page) down to the
  // audio-player footer — and sizes the box to the largest 16:9 that fits.
  // A static calc() can't know the per-page content above, hence measuring.
  function fitAvailable(node: HTMLElement) {
    const update = () => {
      if (document.fullscreenElement) {
        node.style.maxHeight = '';
        node.style.maxWidth = '';
        return;
      }
      const top = Math.max(0, node.getBoundingClientRect().top);
      const footer = document.querySelector('footer.player');
      const limit = footer ? footer.getBoundingClientRect().top : window.innerHeight;
      const avail = Math.max(180, limit - top - 16);
      node.style.maxHeight = avail + 'px';
      node.style.maxWidth = (avail * 16) / 9 + 'px';
    };
    const raf = () => requestAnimationFrame(update);
    raf(); // after first layout
    const ro = new ResizeObserver(raf);
    ro.observe(document.body);
    // body в оболочке фиксирован по высоте (скроллится контент-контейнер),
    // поэтому сворачивание шапки над плеером body не трогает — следим за
    // родителем: его высота меняется вместе с шапкой.
    if (node.parentElement) ro.observe(node.parentElement);
    window.addEventListener('resize', raf);
    window.addEventListener('scroll', raf, { passive: true });
    document.addEventListener('fullscreenchange', raf);
    return {
      destroy() {
        ro.disconnect();
        window.removeEventListener('resize', raf);
        window.removeEventListener('scroll', raf);
        document.removeEventListener('fullscreenchange', raf);
      },
    };
  }

  function revealControls() {
    showControls = true;
    clearTimeout(hideTimer);
    hideTimer = setTimeout(() => (showControls = playing ? false : true), 5000);
  }
  function hideControlsNow() {
    clearTimeout(hideTimer);
    showControls = false;
  }

  // ── Touch UX, YouTube grammar ─────────────────────────────────────────
  // Tap = toggle controls; double-tap on the side thirds = ±10s (repeats
  // accumulate into one indicator); double-tap centre = play/pause. Desktop
  // keeps click = play/pause, double-click = fullscreen.
  const isTouch = window.matchMedia('(pointer: coarse)').matches;
  let lastTapAt = 0;
  let tapTimer: ReturnType<typeof setTimeout> | null = null;
  let seekFlash: { side: 'l' | 'r'; total: number } | null = null;
  let seekFlashTimer: ReturnType<typeof setTimeout> | null = null;

  function flashSeek(side: 'l' | 'r') {
    seekFlash = seekFlash && seekFlash.side === side ? { side, total: seekFlash.total + 10 } : { side, total: 10 };
    if (seekFlashTimer) clearTimeout(seekFlashTimer);
    seekFlashTimer = setTimeout(() => (seekFlash = null), 700);
    seekBy(side === 'l' ? -10 : 10);
  }
  function onVideoClick(e: MouseEvent) {
    if (!isTouch) {
      togglePlay();
      return;
    }
    const now = Date.now();
    if (now - lastTapAt < 350) {
      lastTapAt = 0;
      if (tapTimer) clearTimeout(tapTimer);
      const rect = container.getBoundingClientRect();
      const frac = (e.clientX - rect.left) / rect.width;
      if (frac < 0.35) flashSeek('l');
      else if (frac > 0.65) flashSeek('r');
      else togglePlay();
      return;
    }
    lastTapAt = now;
    // Wait out the double-tap window before toggling the controls.
    tapTimer = setTimeout(() => {
      if (showControls) hideControlsNow();
      else revealControls();
    }, 350);
  }


  let offs: Array<() => void> = [];
  onMount(() => {
    hotkeyContext.set('video');
    loadedMediaId = mediaId;
    loadData().catch((e) => (loadError = (e as Error).message || 'Не удалось загрузить видео'));
    // YouTube-equivalent keyboard shortcuts.
    offs = [
      register('video', 'Space', togglePlay),
      register('video', 'k', togglePlay),
      register('video', 'f', toggleFullscreen),
      register('video', 'm', toggleMute),
      register('video', 'ArrowRight', () => seekBy(5)),
      register('video', 'ArrowLeft', () => seekBy(-5)),
      register('video', 'l', () => seekBy(10)),
      register('video', 'j', () => seekBy(-10)),
      register('video', 'ArrowUp', () => changeVolume(0.05)),
      register('video', 'ArrowDown', () => changeVolume(-0.05)),
      register('video', 'c', cycleSubtitle),
      register('video', 'Home', () => (video.currentTime = 0)),
      register('video', 'End', () => void seekAbsolute(absDur)),
      register('video', ',', () => frameStep(-1)),
      register('video', '.', () => frameStep(1)),
      register('video', 'Shift+<', () => cycleSpeed(-1)),
      register('video', 'Shift+>', () => cycleSpeed(1)),
      register('video', 'Shift+N', goNext),
      register('video', 'Shift+P', goPrev),
      // TV remote transport buttons.
      register('video', 'MediaPlayPause', togglePlay),
      register('video', 'MediaPlay', () => {
        if (video.paused) void video.play();
      }),
      register('video', 'MediaPause', () => video.pause()),
      register('video', 'MediaStop', () => video.pause()),
      register('video', 'MediaFastForward', () => seekBy(10)),
      register('video', 'MediaRewind', () => seekBy(-10)),
      register('video', 'MediaTrackNext', goNext),
      register('video', 'MediaTrackPrevious', goPrev),
      // Chapters keep Shift+Arrows (not a YouTube key, but useful when present).
      register('video', 'Shift+ArrowRight', nextChapter),
      register('video', 'Shift+ArrowLeft', prevChapter),
      ...Array.from({ length: 10 }, (_, n) =>
        register('video', String(n), () => seekToFraction(n / 10)),
      ),
    ];
    document.addEventListener('fullscreenchange', onFsChange);
    startWatchdog();
  });

  // Watchdog (#17): if playback should be running but the time isn't advancing,
  // nudge it (re-play, reload HLS, hop a buffer hole) instead of freezing.
  let lastT = 0;
  let stalls = 0;
  let watchdog: ReturnType<typeof setInterval>;
  function startWatchdog() {
    watchdog = setInterval(() => {
      if (!video || video.paused || video.ended || video.seeking || video.readyState < 2) {
        lastT = video?.currentTime ?? 0;
        stalls = 0;
        return;
      }
      if (Math.abs(video.currentTime - lastT) < 0.05) {
        stalls++;
        void video.play().catch(() => {});
        if (hls && stalls >= 2) hls.startLoad();
        if (stalls >= 3) {
          video.currentTime = video.currentTime + 0.2; // skip a stuck segment/hole
          stalls = 0;
        }
      } else {
        stalls = 0;
      }
      lastT = video.currentTime;
    }, 3000);
  }

  function onFsChange() {
    isFullscreen = !!document.fullscreenElement;
    // Телефоны: фуллскрин широкоформатного видео сам поворачивает экран в
    // альбомную ориентацию (lock работает только внутри fullscreen; iOS
    // Safari его не реализует — молча пропускаем).
    const so = screen.orientation as ScreenOrientation & {
      lock?: (o: string) => Promise<void>;
      unlock?: () => void;
    };
    if (isFullscreen && isTouch && video && video.videoWidth >= video.videoHeight) {
      so.lock?.('landscape').catch(() => {});
    } else if (!isFullscreen) {
      try {
        so.unlock?.();
      } catch {
        /* не поддерживается — ок */
      }
    }
  }

  onDestroy(() => {
    destroyed = true;
    loadGen++;
    offs.forEach((o) => o());
    hotkeyContext.set('audio');
    document.removeEventListener('fullscreenchange', onFsChange);
    clearTimeout(hideTimer);
    clearInterval(watchdog);
    // Absolute timeline: after an HLS re-package position is element-local only.
    if (video && !switching && position + timeOffset > 0)
      putVideoResume(mediaType, mediaId, position + timeOffset, true);
    if (hls) hls.destroy();
  });

  $: if (subtitleSize) localStorage.setItem('subSize', subtitleSize);
</script>

<div
  class="vp"
  class:fs={isFullscreen}
  use:fitAvailable
  bind:this={container}
  on:mousemove={() => !isTouch && revealControls()}
  role="application"
>
  <!-- svelte-ignore a11y-media-has-caption -->
  <video
    bind:this={video}
    on:click={onVideoClick}
    on:dblclick={() => !isTouch && toggleFullscreen()}
    on:play={() => (playing = true)}
    on:pause={() => (playing = false)}
    on:timeupdate={onTimeUpdate}
    on:loadedmetadata={() => {
      updateDuration();
      applyAudioPreference();
      applySpeed();
      if (playOnLoad) {
        playOnLoad = false;
        void video.play();
      }
    }}
    on:durationchange={updateDuration}
    on:ended={onEnded}
    on:error={() => effMode === 'raw' && !unsupported && fallbackToHls()}
    class={'sub-' + subtitleSize.toLowerCase()}
  >
    {#each subtitles as s, i}
      <track
        kind="subtitles"
        src={`/api/v1/video/subtitles/${mediaType}/${mediaId}/${s.id}`}
        srclang={s.language}
        label={s.label}
        default={i === activeSub}
      />
    {/each}
  </video>

  {#if unsupported}
    <div class="resume">
      <div class="resume-box card unsupported">
        <p>{unsupported}</p>
      </div>
    </div>
  {:else if loadError}
    <div class="resume">
      <div class="resume-box card unsupported">
        <p>Не удалось открыть видео: {loadError}</p>
      </div>
    </div>
  {/if}

  {#if showResume}
    <div class="resume">
      <div class="resume-box card">
        <p>Продолжить с {fmtDuration(resumeAt)}?</p>
        <div class="resume-actions">
          <button class="primary" on:click={resumePlayback}>Продолжить</button>
          <button on:click={startOver}>С начала</button>
        </div>
      </div>
    </div>
  {/if}

  {#if isTouch && showControls && !showResume}
    <div class="tapctl">
      {#if prevHref}
        <button on:click|stopPropagation={goPrev} title="Предыдущее"><Icon name="skip-back" size={22} /></button>
      {/if}
      <button class="big" on:click|stopPropagation={togglePlay} title="Play/Pause">
        <Icon name={playing ? 'pause' : 'play'} size={30} />
      </button>
      {#if nextHref}
        <button on:click|stopPropagation={goNext} title="Следующее"><Icon name="skip-forward" size={22} /></button>
      {/if}
    </div>
  {/if}
  {#if seekFlash}
    <div class="seekflash" class:l={seekFlash.side === 'l'} class:r={seekFlash.side === 'r'}>
      {seekFlash.side === 'l' ? '−' : '+'}{seekFlash.total} с
    </div>
  {/if}

  {#if showControls && isFullscreen && title}
    <div class="titlebar">{title}</div>
  {/if}
  {#if showControls}
    <div class="bar">
      <div
        class="scrub"
        on:mousemove={onProgressHover}
        on:mouseleave={onProgressLeave}
        on:click={onSeekClick}
        on:keydown={onScrubKey}
        role="slider"
        tabindex="0"
        aria-label="Перемотка"
        aria-valuenow={position}
      >
        <div class="played" style={`width:${absDur ? (absPos / absDur) * 100 : 0}%`}></div>
        {#if hover?.cue}
          <div
            class="thumb"
            style={`left:${hover.x}px; background-image:url('${hover.cue.url}'); background-position:-${hover.cue.x}px -${hover.cue.y}px; width:${hover.cue.w}px; height:${hover.cue.h}px`}
          >
            <span class="thumb-time">{fmtDuration(hover.time)}</span>
          </div>
        {:else if hover}
          <div class="timebubble" style={`left:${hover.x}px`}>{fmtDuration(hover.time)}</div>
        {/if}
      </div>
      <div class="buttons">
        <button on:click={togglePlay} title="Play/Pause (Space)"><Icon name={playing ? 'pause' : 'play'} size={18} /></button>
        {#if nextHref}
          <button on:click={goNext} title="Следующее (Shift+N)"><Icon name="skip-forward" size={18} /></button>
          <button
            class="atoggle"
            class:on={autoAdvance}
            on:click={toggleAutoAdvance}
            title={autoAdvance ? 'Автопереход включён' : 'Автопереход выключен'}
            aria-pressed={autoAdvance}><Icon name="repeat" size={18} /></button
          >
        {/if}
        {#if chapters.length >= 2}
          <button on:click={prevChapter} title="Предыдущая глава"><Icon name="chevron-left" size={18} /></button>
          <button on:click={nextChapter} title="Следующая глава"><Icon name="chevron-right" size={18} /></button>
        {/if}
        <span class="time">{fmtDuration(absPos)} / {fmtDuration(absDur)}</span>
        <span class="spacer"></span>
        <!-- Volume is the single global control in the bottom player panel. -->
        <button on:click={() => api.download(`/video/download/${mediaType}/${mediaId}`)} title="Скачать"><Icon name="download" size={18} /></button>
        <button on:click={() => (showSettings = !showSettings)} title="Настройки"><Icon name="settings" size={18} /></button>
        <button on:click={toggleFullscreen} title="Полный экран (F)"><Icon name="maximize" size={18} /></button>
      </div>

      {#if showSettings}
        <div class="settings card" use:clickOutside={() => (showSettings = false)}>
          <label
            >Режим
            <select value={effMode} on:change={onModeChange}>
              <option value="raw">Оригинал</option>
              <option value="hls">HLS</option>
            </select>
          </label>
          <label
            >Скорость
            <select value={speed} on:change={onSpeedChange}>
              {#each SPEEDS as s}<option value={s}>{s === 1 ? 'Обычная' : s + '×'}</option>{/each}
            </select>
          </label>
          {#if audioOptions.length > 1}
            <label
              >Аудиодорожка
              <select value={activeAudio} on:change={onAudioChange}>
                {#each audioOptions as a}<option value={a.pos}>{a.label}</option>{/each}
              </select>
            </label>
          {/if}
          {#if subtitles.length}
            <label
              >Субтитры
              <select value={activeSub} on:change={onSubChange}>
                <option value={-1}>Выключено</option>
                {#each subtitles as s, i}<option value={i}>{s.label}</option>{/each}
              </select>
            </label>
            <label
              >Размер субтитров
              <select bind:value={subtitleSize}>
                <option value="S">S</option>
                <option value="M">M</option>
                <option value="L">L</option>
              </select>
            </label>
          {/if}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .vp {
    position: relative;
    background: #000;
    width: 100%;
    aspect-ratio: 16 / 9;
    overflow: hidden;
    /* Fit the visible content area: on wide screens (TV) a full-width 16:9 box
       ran taller than the row between the header and the audio-player footer,
       so the footer overlapped the picture. Clamp the height to what's
       actually available and cap the width to match, keeping the box as large
       as possible — letterboxed, never hidden. */
    /* Initial guess before the first JS measurement (fitAvailable refines). */
    max-height: calc(100vh - var(--header-height) - var(--player-height) - 32px);
    max-width: calc((100vh - var(--header-height) - var(--player-height) - 32px) * 16 / 9);
    margin-inline: auto;
  }
  .vp.fs {
    max-height: none;
    max-width: none;
    margin-inline: 0;
  }
  .vp.fs {
    width: 100vw;
    height: 100vh;
    aspect-ratio: auto;
  }
  video {
    width: 100%;
    height: 100%;
    display: block;
    /* Fill the player/fullscreen box while preserving aspect ratio (no stretch). */
    object-fit: contain;
  }
  video.sub-s::cue {
    font-size: 0.8em;
  }
  video.sub-l::cue {
    font-size: 1.6em;
  }
  /* Touch overlay: centre prev / play-pause / next, YouTube-style. */
  .tapctl {
    position: absolute;
    inset: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 2.4rem;
    pointer-events: none;
  }
  .tapctl button {
    pointer-events: auto;
    width: 54px;
    height: 54px;
    border: none;
    border-radius: var(--radius-pill);
    background: rgba(0, 0, 0, 0.55);
    color: #fff;
    display: grid;
    place-items: center;
  }
  .tapctl .big {
    width: 72px;
    height: 72px;
  }
  /* Double-tap seek indicator; repeats accumulate (−10 → −20 → −30 с). */
  .seekflash {
    position: absolute;
    top: 50%;
    transform: translateY(-50%);
    padding: 0.55rem 1rem;
    border-radius: var(--radius-pill);
    background: rgba(0, 0, 0, 0.6);
    color: #fff;
    font-size: 1.05rem;
    font-variant-numeric: tabular-nums;
    pointer-events: none;
  }
  .seekflash.l {
    left: 8%;
  }
  .seekflash.r {
    right: 8%;
  }
  .titlebar {
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
    padding: 0.9rem 1.2rem 2rem;
    background: linear-gradient(rgba(0, 0, 0, 0.65), transparent);
    color: #fff;
    font-size: 1.05rem;
    font-weight: 600;
    text-shadow: 0 1px 4px rgba(0, 0, 0, 0.8);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    pointer-events: none;
  }
  .bar {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    padding: 0.5rem 0.75rem 0.75rem;
    background: linear-gradient(transparent, rgba(0, 0, 0, 0.7));
    color: #fff;
  }
  .scrub {
    position: relative;
    height: 6px;
    background: rgba(255, 255, 255, 0.3);
    border-radius: 3px;
    cursor: pointer;
  }
  /* Touch / TV: a fat seek bar and bigger buttons so it's easy to hit (#3). */
  @media (pointer: coarse) {
    .scrub {
      height: 16px;
    }
    .buttons button {
      font-size: 1.3rem;
      padding: 0.5rem;
    }
  }
  .played {
    height: 100%;
    background: var(--accent);
    border-radius: 3px;
  }
  .resume {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
    background: rgba(0, 0, 0, 0.4);
  }
  .unsupported {
    max-width: 32rem;
    line-height: 1.5;
  }
  .resume-actions {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }
  .thumb {
    position: absolute;
    bottom: 14px;
    transform: translateX(-50%);
    border: 2px solid #fff;
    background-repeat: no-repeat;
    background-color: #000;
    pointer-events: none;
  }
  .thumb-time {
    position: absolute;
    bottom: 2px;
    left: 50%;
    transform: translateX(-50%);
    font-size: 0.7rem;
    color: #fff;
    background: rgba(0, 0, 0, 0.7);
    padding: 0 0.25rem;
    border-radius: 3px;
    white-space: nowrap;
  }
  .timebubble {
    position: absolute;
    bottom: 14px;
    transform: translateX(-50%);
    font-size: 0.75rem;
    color: #fff;
    background: rgba(0, 0, 0, 0.8);
    padding: 0.1rem 0.4rem;
    border-radius: 4px;
    pointer-events: none;
    white-space: nowrap;
  }
  .buttons {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-top: 0.4rem;
  }
  .buttons button {
    background: none;
    border: none;
    color: #fff;
    font-size: 1rem;
    cursor: pointer;
  }
  .time {
    font-size: 0.8rem;
  }
  .spacer {
    flex: 1;
  }
  .settings {
    position: absolute;
    right: 0.75rem;
    bottom: 70px;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    color: var(--text-primary);
    background: var(--bg-elevated);
    box-shadow: var(--shadow-2);
    z-index: var(--z-menu);
  }
  .settings label {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
  }
  .atoggle {
    color: rgba(255, 255, 255, 0.55);
  }
  .atoggle.on {
    color: var(--accent);
  }
</style>
