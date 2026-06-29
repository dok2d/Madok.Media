<script lang="ts">
  import { player } from '../stores/player';
  import { engine } from '../audio/engine';

  function fmt(sec?: number): string {
    if (!sec) return '';
    const m = Math.floor(sec / 60);
    const s = Math.floor(sec % 60)
      .toString()
      .padStart(2, '0');
    return `${m}:${s}`;
  }
</script>

<div class="head">
  <h1>Очередь воспроизведения</h1>
  {#if $player.queue.length}
    <button class="link" on:click={() => engine.clearQueue()}>Очистить</button>
  {/if}
</div>

{#if $player.queue.length === 0}
  <p class="muted">Очередь пуста.</p>
{:else}
  <table class="tl">
    <tbody>
      {#each $player.queue as t, i (t.id + '-' + i)}
        <tr class:active={i === $player.activeIndex}>
          <td class="num">
            <button class="link" title="Воспроизвести" on:click={() => engine.setActiveIndex(i)}
              >{#if i === $player.activeIndex}▶{:else}{i + 1}{/if}</button
            >
          </td>
          <td class="title">
            {#if t.album_id}
              <a class="titlelink" href={`#/music/albums/${t.album_id}?track=${t.id}`}>{t.title}</a>
            {:else}{t.title}{/if}
          </td>
          <td class="muted">
            {#if t.artist_id}<a href={'#/music/artists/' + t.artist_id}>{t.artist_name ?? ''}</a
              >{:else}{t.artist_name ?? ''}{/if}
          </td>
          <td class="muted">
            {#if t.album_id}<a href={'#/music/albums/' + t.album_id}>{t.album_title ?? ''}</a
              >{:else}{t.album_title ?? ''}{/if}
          </td>
          <td class="muted dur">{fmt(t.duration_seconds)}</td>
          <td class="actions">
            <button class="link" title="Убрать из очереди" on:click={() => engine.removeAt(i)}>✕</button>
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
{/if}

<style>
  .head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 1rem;
  }
  .muted {
    color: var(--text-secondary);
  }
  .tl {
    width: 100%;
    border-collapse: collapse;
  }
  .tl td {
    padding: 0.35rem 0.5rem;
    border-bottom: 1px solid var(--border);
  }
  tr.active {
    background: var(--bg-secondary);
  }
  .num {
    width: 2rem;
    text-align: right;
  }
  .dur {
    text-align: right;
    width: 4rem;
  }
  .actions {
    width: 2rem;
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
  }
  .titlelink {
    color: var(--text-primary);
    text-decoration: none;
  }
  .titlelink:hover {
    text-decoration: underline;
    color: var(--accent);
  }
  .tl td a:hover {
    text-decoration: underline;
  }
</style>
