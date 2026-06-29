<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { api } from '../api/client';
  import { hotkeyContext, register } from '../stores/hotkeys';
  import { selectAudioTrack, nextChapterTime, prevChapterTime, type Chapter } from './tracks';
  import { parseThumbnailVTT, thumbAt, type ThumbCue } from './thumbnails';
  import { getVideoResume, putVideoResume, markWatched } from '../api/history';
  import { player } from '../stores/player';
  import { engine } from '../audio/engine';
  import { push } from 'svelte-spa-router';
  import type HlsJs from 'hls.js';

  export let mediaType: 'movie' | 'episode';
  export let mediaId: string;
  export let audioTracks: { index: number; language: string; is_default?: boolean }[] = [];
  export let langPriority: string[] = ['en'];
  // Optional sibling navigation (e.g. next/previous episode in a series).
  export let nextHref = '';
  export let prevHref = '';

  let container: HTMLDivElement;
  let video: HTMLVideoElement;

  // Playback speed — YouTube-style discrete steps, persisted across the session.
  const SPEEDS = [0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75, 2];
  let speed = Number(localStorage.getItem('videoSpeed') || '1') || 1;
  let activeAudio = -1; // chosen audio track index (-1 = default)

  let rawUrl = '';
  let hlsUrl = '';
  let mode: 'raw' | 'hls' = (localStorage.getItem('videoMode') as 'raw' | 'hls') || 'raw';
  let hls: HlsJs | null = null;

  let playing = false;
  let position = 0;
  let duration = 0;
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
  let hover: { x: number; cue: ThumbCue } | null = null;

  let resumeAt = 0;
  let showResume = false;
  let lastReport = 0;
  let watchedSent = false;

  let hideTimer: ReturnType<typeof setTimeout>;

  async function loadData() {
    const urls = await api.get<{ raw_url: string; hls_url: string }>(
      `/video/play-url/${mediaType}/${mediaId}`,
    );
    rawUrl = urls.raw_url;
    hlsUrl = urls.hls_url;
    subtitles =
      (await api.get<{ subtitles: typeof subtitles }>(`/video/subtitles/${mediaType}/${mediaId}`))
        .subtitles ?? [];
    chapters =
      (await api.get<{ chapters: Chapter[] }>(`/video/chapters/${mediaType}/${mediaId}`)).chapters ?? [];
    try {
      const vtt = await fetch(`/api/v1/video/thumbnails/${mediaType}/${mediaId}.vtt`, {
        credentials: 'include',
      });
      if (vtt.ok) thumbCues = parseThumbnailVTT(await vtt.text());
    } catch {
      /* previews optional */
    }
    try {
      resumeAt = await getVideoResume(mediaType, mediaId);
      showResume = resumeAt > 5;
    } catch {
      /* no resume */
    }
    await attachSource();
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
    position = video.currentTime;
    const now = Date.now();
    if (now - lastReport >= 5000) {
      lastReport = now;
      putVideoResume(mediaType, mediaId, position);
    }
    if (!watchedSent && mediaType === 'episode' && duration > 0 && position >= 0.9 * duration) {
      watchedSent = true;
      markWatched(mediaId);
    }
  }

  async function attachSource() {
    if (hls) {
      hls.destroy();
      hls = null;
    }
    // The chosen audio track is selected server-side by re-packaging the HLS
    // stream with the matching ffmpeg -map (browsers can't switch audio on raw).
    const hlsSrc = activeAudio >= 0 ? `${hlsUrl}?a=${activeAudio}` : hlsUrl;
    const nativeHls = video.canPlayType('application/vnd.apple.mpegurl') !== '';
    if (mode === 'hls' && !nativeHls) {
      const Hls = (await import('hls.js')).default;
      if (Hls.isSupported()) {
        hls = new Hls();
        hls.loadSource(hlsSrc);
        hls.attachMedia(video);
        return;
      }
    }
    video.src = mode === 'hls' ? hlsSrc : rawUrl;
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
    video.currentTime = Math.max(0, Math.min(duration, video.currentTime + d));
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

  // Audio-track options come from the file metadata (absolute stream index);
  // selection is applied server-side by re-packaging HLS with that -map.
  $: audioOptions = audioTracks.map((a, i) => ({
    idx: a.index,
    label: a.language ? a.language : 'дорожка ' + (i + 1),
  }));
  // Reflect the default track in the selector (display only; raw mode ignores it).
  $: if (activeAudio < 0 && audioTracks.length) {
    activeAudio = (audioTracks.find((a) => a.is_default) ?? audioTracks[0]).index;
  }
  let seekAfter = 0; // restore playback position after a source reload
  async function selectAudio(idx: number) {
    if (idx === activeAudio) return;
    activeAudio = idx;
    if (mode !== 'hls') {
      mode = 'hls'; // raw playback can't switch audio; force server-side HLS
      localStorage.setItem('videoMode', 'hls');
    }
    seekAfter = video.currentTime;
    const wasPlaying = !video.paused;
    await attachSource();
    if (wasPlaying) void video.play();
  }
  function onAudioChange(e: Event) {
    void selectAudio(Number((e.currentTarget as HTMLSelectElement).value));
  }

  function seekToFraction(f: number) {
    if (duration) video.currentTime = f * duration;
  }
  function frameStep(dir: number) {
    if (video.paused) video.currentTime = Math.max(0, video.currentTime + dir / 30); // ~30fps
  }
  function goNext() {
    if (nextHref) push(nextHref);
  }
  function goPrev() {
    if (prevHref) push(prevHref);
  }
  function onEnded() {
    goNext(); // auto-advance to the next episode in the series
  }

  function nextChapter() {
    const t = nextChapterTime(chapters, video.currentTime);
    if (t !== null) video.currentTime = t;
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
    localStorage.setItem('videoMode', m);
    await attachSource();
  }

  function toggleFullscreen() {
    if (!document.fullscreenElement) container.requestFullscreen?.();
    else document.exitFullscreen?.();
  }

  function onProgressHover(e: MouseEvent) {
    const bar = e.currentTarget as HTMLElement;
    const rect = bar.getBoundingClientRect();
    const frac = (e.clientX - rect.left) / rect.width;
    const time = frac * duration;
    const cue = thumbAt(thumbCues, time);
    hover = cue ? { x: e.clientX - rect.left, cue } : null;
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
    video.currentTime = ((e.clientX - rect.left) / rect.width) * duration;
  }

  function revealControls() {
    showControls = true;
    clearTimeout(hideTimer);
    hideTimer = setTimeout(() => (showControls = playing ? false : true), 3000);
  }

  function fmt(s: number): string {
    if (!s || isNaN(s)) return '0:00';
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    const sec = Math.floor(s % 60)
      .toString()
      .padStart(2, '0');
    return h > 0 ? `${h}:${m.toString().padStart(2, '0')}:${sec}` : `${m}:${sec}`;
  }

  let offs: Array<() => void> = [];
  onMount(() => {
    hotkeyContext.set('video');
    loadData();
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
      register('video', 'End', () => (video.currentTime = duration)),
      register('video', ',', () => frameStep(-1)),
      register('video', '.', () => frameStep(1)),
      register('video', 'Shift+<', () => cycleSpeed(-1)),
      register('video', 'Shift+>', () => cycleSpeed(1)),
      register('video', 'Shift+N', goNext),
      register('video', 'Shift+P', goPrev),
      // Chapters keep Shift+Arrows (not a YouTube key, but useful when present).
      register('video', 'Shift+ArrowRight', nextChapter),
      register('video', 'Shift+ArrowLeft', prevChapter),
      ...Array.from({ length: 10 }, (_, n) =>
        register('video', String(n), () => seekToFraction(n / 10)),
      ),
    ];
    document.addEventListener('fullscreenchange', onFsChange);
  });

  function onFsChange() {
    isFullscreen = !!document.fullscreenElement;
  }

  onDestroy(() => {
    offs.forEach((o) => o());
    hotkeyContext.set('audio');
    document.removeEventListener('fullscreenchange', onFsChange);
    clearTimeout(hideTimer);
    if (video && position > 0) putVideoResume(mediaType, mediaId, position, true);
    if (hls) hls.destroy();
  });

  $: if (subtitleSize) localStorage.setItem('subSize', subtitleSize);
</script>

<div
  class="vp"
  class:fs={isFullscreen}
  bind:this={container}
  on:mousemove={revealControls}
  role="application"
>
  <!-- svelte-ignore a11y-media-has-caption -->
  <video
    bind:this={video}
    on:click={togglePlay}
    on:dblclick={toggleFullscreen}
    on:play={() => (playing = true)}
    on:pause={() => (playing = false)}
    on:timeupdate={onTimeUpdate}
    on:loadedmetadata={() => {
      updateDuration();
      applyAudioPreference();
      applySpeed();
      if (seekAfter > 0) {
        video.currentTime = seekAfter;
        seekAfter = 0;
      }
    }}
    on:durationchange={updateDuration}
    on:ended={onEnded}
    on:error={() => mode === 'raw' && setMode('hls')}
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

  {#if showResume}
    <div class="resume">
      <div class="resume-box card">
        <p>Продолжить с {fmt(resumeAt)}?</p>
        <div class="resume-actions">
          <button class="primary" on:click={resumePlayback}>Продолжить</button>
          <button on:click={startOver}>С начала</button>
        </div>
      </div>
    </div>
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
        <div class="played" style={`width:${duration ? (position / duration) * 100 : 0}%`}></div>
        {#if hover}
          <div
            class="thumb"
            style={`left:${hover.x}px; background-image:url('${hover.cue.url}'); background-position:-${hover.cue.x}px -${hover.cue.y}px; width:${hover.cue.w}px; height:${hover.cue.h}px`}
          ></div>
        {/if}
      </div>
      <div class="buttons">
        <button on:click={togglePlay}>{playing ? '⏸' : '▶'}</button>
        {#if chapters.length >= 2}
          <button on:click={prevChapter} title="Предыдущая глава">⤓⏮</button>
          <button on:click={nextChapter} title="Следующая глава">⏭⤓</button>
        {/if}
        <span class="time">{fmt(position)} / {fmt(duration)}</span>
        <span class="spacer"></span>
        <!-- Volume is the single global control in the bottom player panel. -->
        <button on:click={() => (showSettings = !showSettings)} title="Настройки">⚙</button>
        <button on:click={toggleFullscreen} title="Полный экран (F)">⛶</button>
      </div>

      {#if showSettings}
        <div class="settings card">
          <label
            >Режим
            <select value={mode} on:change={onModeChange}>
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
                {#each audioOptions as a}<option value={a.idx}>{a.label}</option>{/each}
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
  }
  video.sub-s::cue {
    font-size: 0.8em;
  }
  video.sub-l::cue {
    font-size: 1.6em;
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
    pointer-events: none;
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
  }
  .settings label {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
  }
</style>
