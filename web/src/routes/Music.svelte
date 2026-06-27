<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Track } from '../api/types';
  import { playQueue } from '../stores/player';

  let recent: Track[] = [];
  let error = '';

  onMount(async () => {
    try {
      const res = await api.get<{ data: Track[] }>('/sections/recent-added', { type: 'music', limit: 12 });
      recent = res.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

<h1>Музыка</h1>
{#if error}<p class="err">{error}</p>{/if}
<section>
  <h2>Недавно добавленные</h2>
  {#if recent.length === 0}
    <p class="muted">Пока пусто — добавьте файлы в библиотеку.</p>
  {:else}
    <ul class="tracklist">
      {#each recent as t, i}
        <li>
          <button class="link" on:click={() => playQueue(recent, i)}>▶</button>
          <span>{t.title}</span><span class="muted">{t.artist_name ?? ''}</span>
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .muted {
    color: var(--text-secondary);
  }
  .err {
    color: var(--danger);
  }
  .tracklist {
    list-style: none;
    padding: 0;
  }
  .tracklist li {
    display: flex;
    gap: 0.75rem;
    padding: 0.3rem 0;
    align-items: center;
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
  }
</style>
