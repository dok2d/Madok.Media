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

  const PRESET_SECONDS = 25; // auto-rotate cadence
  const BLEND_SECONDS = 2.7;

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

  function flashName(name: string) {
    presetName = name;
    showName = true;
    if (nameFlash) clearTimeout(nameFlash);
    nameFlash = setTimeout(() => (showName = false), 2500);
  }

  function nextPreset(random = true, blend = BLEND_SECONDS) {
    if (!visualizer) return;
    const usable = presetKeys.filter((k) => !broken.has(k));
    if (usable.length === 0) {
      error = 'Ни один пресет не загрузился.';
      return;
    }
    const key = random
      ? usable[Math.floor(Math.random() * usable.length)]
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
        rotate = setInterval(() => nextPreset(), PRESET_SECONDS * 1000);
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
      if (e.key === 'Escape') {
        e.preventDefault();
        dispatch('close');
      } else if (e.key === ' ') {
        e.preventDefault();
        void engine.togglePlay();
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        nextPreset(false);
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
      {/if}
    </div>
    <button class="close" title="Закрыть (Esc)" on:click={() => dispatch('close')}>
      <Icon name="x" size={20} />
    </button>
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
