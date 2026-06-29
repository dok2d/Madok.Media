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
          <td class="cov">
            <button class="covbtn" title="Воспроизвести" on:click={() => engine.setActiveIndex(i)}>
              {#if i === $player.activeIndex}<span class="ph">▶</span>
              {:else if t.album_id}<img src={`/api/v1/covers/${t.album_id}?size=128`} alt="" loading="lazy" />
              {:else}<span class="ph">{i + 1}</span>{/if}
            </button>
          </td>
          <td class="title">
            {#if t.album_id}
              <a class="titlelink" href={`#/music/albums/${t.album_id}?track=${t.id}`}>{t.title}</a>
            {:else}{t.title}{/if}{#if t.artist_name}<span class="inlineartist"> — {#if t.artist_id}<a
                  href={'#/music/artists/' + t.artist_id}>{t.artist_name}</a
                >{:else}{t.artist_name}{/if}</span
              >{/if}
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
  .cov {
    width: 48px;
  }
  .covbtn {
    border: none;
    background: none;
    padding: 0;
    cursor: pointer;
    width: 40px;
    height: 40px;
  }
  .covbtn img {
    width: 40px;
    height: 40px;
    border-radius: 4px;
    object-fit: cover;
  }
  .covbtn .ph {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 40px;
    height: 40px;
    border-radius: 4px;
    background: var(--bg-secondary);
    color: var(--text-secondary);
  }
  .inlineartist {
    color: var(--text-secondary);
  }
  .inlineartist a {
    color: inherit;
    text-decoration: none;
  }
  .inlineartist a:hover {
    text-decoration: underline;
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
