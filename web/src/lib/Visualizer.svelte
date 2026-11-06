<script lang="ts">
  // MilkDrop-style fullscreen visualizer (Butterchurn — the WebGL port of
  // MilkDrop 2). Opens from the player's album art. The heavy modules load
  // lazily (separate chunk); audio comes from a dedicated tap off the engine's
  // master bus, so EQ/limiter shape what you see, exactly like Winamp did.
  //
  // How MilkDrop works under the hood (and what Butterchurn reimplements):
  // per-frame preset equations react to bass/mid/treble levels, drive a warp
  // mesh that distorts the PREVIOUS frame (feedback loop), then waveform/
  // shape draws and a composite shader produce the final image; presets blend
  // into each other. We rotate presets on a timer; click = next preset.
  import { onMount, createEventDispatcher } from 'svelte';
  import { engine } from '../audio/engine';
  import { player } from '../stores/player';
  import Icon from './Icon.svelte';

  const dispatch = createEventDispatcher<{ close: void }>();

  const PRESET_SECONDS = 25; // fallback cadence when the track has no BPM
  const BLEND_SECONDS = 2.7;

  // ── Настроение: трек → категория пресетов ────────────────────────────
  // Дескрипторы Essentia/MusiCNN знают характер трека; пресеты MilkDrop —
  // по именам (сцена даёт выразительные названия). Совпадение неточное, но
  // смещает ротацию: на балладе не полыхает кислотный стробоскоп.
  type Mood = 'calm' | 'mid' | 'energetic';
  const CALM_TAGS = ['chillout', 'chill', 'ambient', 'mellow', 'easy listening', 'acoustic', 'classical', 'soft', 'quiet', 'sad', 'slow', 'jazz', 'folk', 'ballad', 'instrumental piano'];
  const ENERGETIC_TAGS = ['dance', 'electronic', 'electro', 'techno', 'house', 'trance', 'rock', 'hard rock', 'metal', 'heavy metal', 'punk', 'party', 'club', 'drum and bass', 'rap', 'hip-hop'];
  function trackMood(t: { ml_tags?: Record<string, number>; danceability?: number } | null): Mood {
    if (!t) return 'mid';
    let calm = 0;
    let energetic = 0;
    for (const [tag, p] of Object.entries(t.ml_tags ?? {})) {
      const lc = tag.toLowerCase();
      if (CALM_TAGS.some((w) => lc.includes(w))) calm += p;
      if (ENERGETIC_TAGS.some((w) => lc.includes(w))) energetic += p;
    }
    // Танцевальность — второй голос, когда теги молчат или спорят.
    const d = t.danceability;
    if (d !== undefined && d !== null) {
      if (d >= 1.25) energetic += 0.5;
      else if (d <= 0.85) calm += 0.5;
    }
    if (energetic > calm + 0.25) return 'energetic';
    if (calm > energetic + 0.25) return 'calm';
    return 'mid';
  }

  const CALM_PRESET_WORDS = ['aqua', 'calm', 'drift', 'slow', 'soft', 'dream', 'flow', 'liquid', 'zen', 'ocean', 'water', 'cloud', 'gentle', 'ambient', 'moon', 'aurora', 'mystic'];
  const ENERGETIC_PRESET_WORDS = ['storm', 'fire', 'hyper', 'acid', 'rave', 'electric', 'chaos', 'warp', 'speed', 'dance', 'disco', 'flash', 'pulse', 'bomb', 'explos', 'inferno', 'laser', 'strobe'];
  function presetMood(name: string): Mood {
    const lc = name.toLowerCase();
    if (ENERGETIC_PRESET_WORDS.some((w) => lc.includes(w))) return 'energetic';
    if (CALM_PRESET_WORDS.some((w) => lc.includes(w))) return 'calm';
    return 'mid'; // нейтральные подходят всем
  }

  let canvas: HTMLCanvasElement;
  let error = '';
  let presetName = '';
  let nameFlash: ReturnType<typeof setTimeout> | null = null;
  let showName = false;

  let visualizer: {
    connectAudio(n: AudioNode): void;
    loadPreset(p: unknown, blend: number): Promise<void>;
    setRendererSize(w: number, h: number): void;
    render(): void;
  } | null = null;
  let tap: { ctx: AudioContext; node: AudioNode } | null = null;
  let raf = 0;
  let rotate: ReturnType<typeof setInterval> | null = null;
  let presetKeys: string[] = [];
  let presets: Record<string, unknown> = {};
  let currentKey = '';
  // Presets whose compiled WASM failed to load or trapped mid-render
  // (e.g. «integer overflow» in wave equations) — excluded until reopen.
  const broken = new Set<string>();

  // Preset taste, persistent per browser: disliked never rotate in again,
  // liked get picked more often. Presets live client-side, so localStorage
  // (not the server) is their home.
  const LIKED_KEY = 'vis:liked-presets';
  const DISLIKED_KEY = 'vis:disliked-presets';
  function loadSet(key: string): Set<string> {
    try {
      return new Set(JSON.parse(localStorage.getItem(key) || '[]'));
    } catch {
      return new Set();
    }
  }
  let likedPresets = loadSet(LIKED_KEY);
  let dislikedPresets = loadSet(DISLIKED_KEY);
  function saveSet(key: string, s: Set<string>) {
    localStorage.setItem(key, JSON.stringify([...s]));
  }
  $: presetLiked = likedPresets.has(currentKey);

  function likePreset() {
    if (!currentKey) return;
    if (likedPresets.has(currentKey)) likedPresets.delete(currentKey);
    else {
      likedPresets.add(currentKey);
      dislikedPresets.delete(currentKey);
      saveSet(DISLIKED_KEY, dislikedPresets);
    }
    likedPresets = likedPresets; // trigger reactivity
    saveSet(LIKED_KEY, likedPresets);
  }

  function dislikePreset() {
    if (!currentKey) return;
    dislikedPresets.add(currentKey);
    likedPresets.delete(currentKey);
    likedPresets = likedPresets;
    saveSet(DISLIKED_KEY, dislikedPresets);
    saveSet(LIKED_KEY, likedPresets);
    nextPreset();
  }

  let rotatePaused = false;
  function toggleRotate() {
    rotatePaused = !rotatePaused;
    if (rotatePaused) {
      if (rotate) clearInterval(rotate);
      rotate = null;
    } else {
      scheduleRotate();
    }
  }

  // Смена пресета — по музыкальной сетке, а не по секундомеру: интервал =
  // 32 бита трека (кламп в разумные секунды), отсчёт с начала трека. Без
  // BPM — прежний таймер. Точная фаза бита не хранится, но перезапуск сетки
  // на смене трека держит переключения «в такт» достаточно убедительно.
  function rotateMs(): number {
    const bpm = track?.bpm;
    if (!bpm || bpm < 40 || bpm > 300) return PRESET_SECONDS * 1000;
    let ms = (60_000 / bpm) * 32;
    while (ms < 14_000) ms *= 2; // очень быстрый темп — 64 бита
    while (ms > 50_000) ms /= 2; // очень медленный — 16 битов
    return ms;
  }
  function scheduleRotate() {
    if (rotate) clearInterval(rotate);
    rotate = null;
    if (!rotatePaused) rotate = setInterval(() => nextPreset(), rotateMs());
  }

  function flashName(name: string) {
    presetName = name;
    showName = true;
    if (nameFlash) clearTimeout(nameFlash);
    nameFlash = setTimeout(() => (showName = false), 2500);
  }

  function nextPreset(random = true, blend = BLEND_SECONDS) {
    if (!visualizer) return;
    let usable = presetKeys.filter((k) => !broken.has(k) && !dislikedPresets.has(k));
    if (usable.length === 0) usable = presetKeys.filter((k) => !broken.has(k));
    if (usable.length === 0) {
      error = 'Ни один пресет не загрузился.';
      return;
    }
    // Настроение трека сужает пул: энергичный трек — энергичные+нейтральные
    // пресеты, спокойный — спокойные+нейтральные. Пусто → без фильтра.
    const mood = trackMood(track);
    if (mood !== 'mid') {
      const fit = usable.filter((k) => {
        const m = presetMood(k);
        return m === mood || m === 'mid';
      });
      if (fit.length >= 5) usable = fit;
    }
    // Random rotation leans toward liked presets without looping only them.
    const likedPool = usable.filter((k) => likedPresets.has(k));
    const pool = random && likedPool.length > 0 && Math.random() < 0.6 ? likedPool : usable;
    const key = random
      ? pool[Math.floor(Math.random() * pool.length)]
      : usable[(usable.indexOf(currentKey) + 1) % usable.length];
    currentKey = key;
    visualizer.loadPreset(presets[key], blend).then(
      () => (error = ''),
      (e: Error) => {
        // v3 compiles presets to WASM; surface failures (e.g. CSP without
        // 'wasm-unsafe-eval') and move on — one preset must not stall us.
        error = 'Пресет не загрузился: ' + e.message;
        broken.add(key);
        nextPreset(random, blend);
      }
    );
    flashName(key);
  }

  function resize() {
    if (!visualizer || !canvas) return;
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    canvas.width = Math.floor(window.innerWidth * dpr);
    canvas.height = Math.floor(window.innerHeight * dpr);
    visualizer.setRendererSize(canvas.width, canvas.height);
  }

  onMount(() => {
    let alive = true;
    (async () => {
      tap = engine.createVisTap();
      if (!tap) {
        error = 'Визуализация доступна во вкладке, где играет звук.';
        return;
      }
      try {
        const [{ default: butterchurn }, { default: presetPack }] = await Promise.all([
          import('butterchurn'),
          import('butterchurn-presets'),
        ]);
        if (!alive) return;
        // v3 exports the record directly; keep the v2 .getPresets() fallback.
        const maybe = presetPack as unknown as { getPresets?: () => Record<string, unknown> };
        presets = typeof maybe.getPresets === 'function' ? maybe.getPresets() : presetPack;
        presetKeys = Object.keys(presets);
        visualizer = butterchurn.createVisualizer(tap.ctx, canvas, {
          width: window.innerWidth,
          height: window.innerHeight,
          pixelRatio: Math.min(window.devicePixelRatio || 1, 2),
        });
        visualizer!.connectAudio(tap.node);
        resize();
        nextPreset();
        scheduleRotate();
        const loop = () => {
          if (!alive) return;
          try {
            visualizer?.render();
          } catch {
            // A preset's WASM can trap at runtime (integer overflow in its
            // wave/frame equations). Blacklist it and hard-swap (no blend —
            // blending keeps rendering the trapping preset) instead of
            // letting the exception kill the render loop for good.
            if (currentKey) broken.add(currentKey);
            nextPreset(true, 0);
          }
          raf = requestAnimationFrame(loop);
        };
        raf = requestAnimationFrame(loop);
      } catch (e) {
        error = 'Не удалось запустить визуализатор: ' + (e as Error).message;
      }
    })();

    const onKey = (e: KeyboardEvent) => {
      // Обработанные здесь клавиши НЕ должны доходить до глобальных хоткеев
      // плеера (стрелки там — перемотка трека): preventDefault не останавливает
      // другие слушатели, нужен stopImmediatePropagation.
      const swallow = () => {
        e.preventDefault();
        e.stopPropagation();
        e.stopImmediatePropagation();
      };
      if (e.key === 'Escape') {
        swallow();
        dispatch('close');
      } else if (e.key === ' ') {
        swallow();
        void engine.togglePlay();
      } else if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
        // Обе стрелки заняты визуализатором — только смена пресета,
        // перемотки быть не должно.
        swallow();
        nextPreset(e.key === 'ArrowLeft'); // влево — случайный, вправо — следующий
      } else if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
        // Вертикальные стрелки на экране визуализатора — громкость.
        swallow();
        // Громкость в сторе — шкала 0..120, не 0..1: шаг 5 ед. (как ±5 % в плеере).
        engine.changeVolume(e.key === 'ArrowUp' ? 5 : -5);
      }
    };
    window.addEventListener('keydown', onKey, true);
    window.addEventListener('resize', resize);

    return () => {
      alive = false;
      cancelAnimationFrame(raf);
      if (rotate) clearInterval(rotate);
      if (nameFlash) clearTimeout(nameFlash);
      if (tap) engine.releaseVisTap(tap.node);
      window.removeEventListener('keydown', onKey, true);
      window.removeEventListener('resize', resize);
    };
  });

  $: track = $player.queue[$player.activeIndex] ?? null;

  // Смена трека: пересброс бит-сетки ротации; если настроение изменилось —
  // мягко уводим в подходящий пресет (долгий бленд, без рывка).
  let lastTrackId = '';
  let lastMood: Mood = 'mid';
  $: if (track && track.id !== lastTrackId) {
    const first = lastTrackId === '';
    lastTrackId = track.id;
    const m = trackMood(track);
    if (visualizer) {
      scheduleRotate();
      if (!first && m !== lastMood) nextPreset(true, BLEND_SECONDS * 1.6);
    }
    lastMood = m;
  }
</script>

<div class="vis" role="presentation">
  <canvas bind:this={canvas} on:click={() => nextPreset()} aria-label="Визуализация"></canvas>

  {#if error}
    <div class="err card">{error}</div>
  {/if}

  <div class="hud">
    <div class="who">
      {#if track}
        <span class="t">{track.title}</span>
        {#if track.artist_name}<span class="a">{track.artist_name}</span>{/if}
        <div class="grp">
          <span class="lbl">Трек</span>
          <button class="ibtn like" class:on={$player.liked} title="Лайк трека (L)" on:click={() => engine.like()}>
            <Icon name="heart" size={16} />
          </button>
          <button class="ibtn" title="Дизлайк трека (D)" on:click={() => engine.dislike()}>
            <Icon name="thumbs-down" size={16} />
          </button>
        </div>
      {/if}
    </div>
    <div class="right">
      <div class="grp">
        <span class="lbl">Пресет</span>
        <button class="ibtn like" class:on={presetLiked} title="Лайк пресета — показывать чаще" on:click={likePreset}>
          <Icon name="heart" size={16} />
        </button>
        <button class="ibtn" title="Дизлайк пресета — больше не показывать" on:click={dislikePreset}>
          <Icon name="thumbs-down" size={16} />
        </button>
        <button
          class="ibtn"
          class:on={rotatePaused}
          title={rotatePaused ? 'Возобновить автосмену пресетов' : 'Приостановить автосмену пресетов'}
          on:click={toggleRotate}
        >
          <Icon name={rotatePaused ? 'play' : 'pause'} size={16} />
        </button>
      </div>
      <button class="close" title="Закрыть (Esc)" on:click={() => dispatch('close')}>
        <Icon name="x" size={20} />
      </button>
    </div>
  </div>

  {#if showName}
    <div class="preset" title="Пресет (клик по экрану — следующий)">{presetName}</div>
  {/if}
</div>

<style>
  .vis {
    position: fixed;
    inset: 0;
    z-index: var(--z-modal, 1000);
    background: #000;
  }
  canvas {
    width: 100%;
    height: 100%;
    display: block;
    cursor: pointer;
  }
  .hud {
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    padding: 1rem 1.2rem;
    background: linear-gradient(rgba(0, 0, 0, 0.55), transparent);
    pointer-events: none;
  }
  .who {
    display: flex;
    flex-direction: column;
    color: #fff;
    text-shadow: 0 1px 4px rgba(0, 0, 0, 0.8);
    min-width: 0;
  }
  .who .t {
    font-weight: 600;
    font-size: 1.05rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .who .a {
    font-size: 0.85rem;
    opacity: 0.8;
  }
  .right {
    display: flex;
    align-items: center;
    gap: 0.6rem;
  }
  /* Labelled control capsules: the caption inside says which entity the
     like/dislike belongs to (track vs preset). */
  .grp {
    pointer-events: auto;
    display: flex;
    align-items: center;
    gap: 0.15rem;
    padding: 0.2rem 0.55rem 0.2rem 0.7rem;
    border-radius: var(--radius-pill);
    background: rgba(0, 0, 0, 0.4);
  }
  .who .grp {
    margin-top: 0.5rem;
    align-self: flex-start;
  }
  .lbl {
    color: rgba(255, 255, 255, 0.7);
    font-size: 0.7rem;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    margin-right: 0.35rem;
  }
  .ibtn {
    background: none;
    border: none;
    color: #fff;
    width: 30px;
    height: 30px;
    border-radius: var(--radius-pill);
    display: grid;
    place-items: center;
    cursor: pointer;
  }
  .ibtn:hover {
    background: rgba(255, 255, 255, 0.15);
  }
  .ibtn.on {
    color: var(--accent);
  }
  .ibtn.like.on :global(svg) {
    fill: currentColor;
  }
  .close {
    pointer-events: auto;
    background: rgba(0, 0, 0, 0.4);
    border: none;
    color: #fff;
    width: 40px;
    height: 40px;
    border-radius: var(--radius-pill);
    display: grid;
    place-items: center;
    cursor: pointer;
  }
  .close:hover {
    background: rgba(0, 0, 0, 0.65);
  }
  .preset {
    position: absolute;
    left: 50%;
    bottom: 6%;
    transform: translateX(-50%);
    max-width: 80%;
    padding: 0.3rem 0.9rem;
    border-radius: var(--radius-pill);
    background: rgba(0, 0, 0, 0.5);
    color: #fff;
    font-size: 0.85rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .err {
    position: absolute;
    top: 50%;
    left: 50%;
    transform: translate(-50%, -50%);
    padding: var(--space-4);
    color: var(--text-primary);
  }
</style>
