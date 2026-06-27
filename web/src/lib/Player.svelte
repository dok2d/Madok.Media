<script lang="ts">
  import { player, togglePlay, next, prev } from '../stores/player';

  // The persistent <audio> element. It is created once here (outside the
  // <Router/>) so navigation never tears it down. Stage 08 wires real src/seek.
  let audioEl: HTMLAudioElement;

  $: track = $player.queue[$player.index] ?? null;

  function fmt(sec: number): string {
    if (!sec || isNaN(sec)) return '0:00';
    const m = Math.floor(sec / 60);
    const s = Math.floor(sec % 60);
    return `${m}:${s.toString().padStart(2, '0')}`;
  }
</script>

<footer class="player" data-testid="player">
  <audio bind:this={audioEl} data-testid="audio-element"></audio>

  <div class="meta">
    {#if track}
      <div class="title">{track.title}</div>
      <div class="sub">{track.artist_name ?? ''}</div>
    {:else}
      <div class="sub">Ничего не играет</div>
    {/if}
  </div>

  <div class="controls">
    <button on:click={prev} aria-label="Предыдущий">⏮</button>
    <button class="primary" on:click={togglePlay} aria-label="Играть/пауза">
      {$player.playing ? '⏸' : '▶'}
    </button>
    <button on:click={next} aria-label="Следующий">⏭</button>
  </div>

  <div class="progress">
    <span>{fmt($player.positionSeconds)}</span>
    <input
      type="range"
      min="0"
      max={$player.durationSeconds || 0}
      value={$player.positionSeconds}
      aria-label="Прогресс"
      disabled={!track}
    />
    <span>{fmt($player.durationSeconds)}</span>
  </div>
</footer>

<style>
  .player {
    grid-area: player;
    display: grid;
    grid-template-columns: 1fr auto 2fr;
    align-items: center;
    gap: 1rem;
    padding: 0 1rem;
    border-top: 1px solid var(--border);
    background: var(--bg-elevated);
  }
  .meta .title {
    font-weight: 600;
  }
  .meta .sub {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
  .controls {
    display: flex;
    gap: 0.5rem;
  }
  .progress {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    color: var(--text-secondary);
    font-size: 0.8rem;
  }
  .progress input {
    flex: 1;
  }
</style>
