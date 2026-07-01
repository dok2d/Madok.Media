<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { totalKeeper } from '../lib/pagedList';
  import type { ListResponse, Movie } from '../api/types';
  import Pager from '../lib/Pager.svelte';
  import VideoCard from '../lib/VideoCard.svelte';

  const LIMIT = 60;
  let videos: Movie[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  const tk = totalKeeper();
  async function load() {
    try {
      const res = await api.get<ListResponse<Movie>>('/music/videos', {
        limit: LIMIT,
        offset: page * LIMIT,
        ...tk.countParam('mv'),
      });
      videos = res.data ?? [];
      total = tk.absorb('mv', res.total);
    } catch (e) {
      error = (e as Error).message;
    }
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }
  onMount(load);
</script>

<h1>Клипы</h1>
{#if error}<p class="err">{error}</p>{/if}
{#if videos.length === 0}
  <p class="muted">Здесь пока ничего нет. Видеофайлы из аудио-библиотеки появятся тут после сканирования.</p>
{:else}
  <div class="grid">
    {#each videos as m (m.id)}
      <VideoCard id={m.id} title={m.title} year={m.year} hasPoster={!!m.poster_path} />
    {/each}
  </div>
  <Pager {page} limit={LIMIT} {total} on:page={onPage} />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    gap: 1rem;
  }
</style>
