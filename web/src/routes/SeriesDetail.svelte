<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Series } from '../api/types';

  export let params: { id?: string } = {};
  let series: Series | null = null;
  let seasons: { number: number }[] = [];
  let episodes: Record<number, { id: string; number: number; title: string; watched: boolean }[]> = {};
  let openSeason = -1;
  let error = '';

  onMount(async () => {
    try {
      const res = await api.get<{ series: Series; seasons: { number: number }[] }>('/series/' + params.id);
      series = res.series;
      seasons = res.seasons ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });

  async function toggleSeason(n: number) {
    openSeason = openSeason === n ? -1 : n;
    if (openSeason === n && !episodes[n]) {
      const res = await api.get<{ episodes: (typeof episodes)[number] }>(`/series/${params.id}/seasons/${n}`);
      episodes[n] = res.episodes ?? [];
      episodes = episodes;
    }
  }
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if series}
  <h1>{series.title}</h1>
  {#if series.description}<p class="muted">{series.description}</p>{/if}
  <h2>Сезоны</h2>
  {#each seasons as s (s.number)}
    <div class="season">
      <button class="season-head" on:click={() => toggleSeason(s.number)}>
        {openSeason === s.number ? '▾' : '▸'} Сезон {s.number}
      </button>
      {#if openSeason === s.number && episodes[s.number]}
        <ul>
          {#each episodes[s.number] as e (e.id)}
            <li>
              <a href={'#/video/episodes/' + e.id}>{e.number}. {e.title}</a>
              {#if e.watched}<span class="badge">просмотрено</span>{/if}
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  {/each}
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .season-head {
    background: none;
    border: none;
    color: var(--text-primary);
    font-size: 1rem;
    cursor: pointer;
    padding: 0.4rem 0;
  }
  ul {
    list-style: none;
    padding: 0 0 0 1.5rem;
  }
  li {
    padding: 0.25rem 0;
    display: flex;
    gap: 0.5rem;
    align-items: center;
  }
  .badge {
    font-size: 0.7rem;
    background: var(--accent);
    color: var(--accent-text);
    padding: 0.1rem 0.4rem;
    border-radius: 999px;
  }
</style>
