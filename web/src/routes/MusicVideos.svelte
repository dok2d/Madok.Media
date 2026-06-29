<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Movie } from '../api/types';
  import Pager from '../lib/Pager.svelte';

  const LIMIT = 60;
  let videos: Movie[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  async function load() {
    try {
      const res = await api.get<ListResponse<Movie>>('/music/videos', {
        limit: LIMIT,
        offset: page * LIMIT,
      });
      videos = res.data ?? [];
      total = res.total ?? 0;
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
  <ul class="grid">
    {#each videos as m}
      <li>
        <a href={'#/video/movies/' + m.id}
          >{m.title}{#if m.year}
            ({m.year}){/if}</a
        >
      </li>
    {/each}
  </ul>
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
    list-style: none;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: 0.5rem;
  }
  .grid li {
    padding: 0.6rem;
    background: var(--bg-secondary);
    border-radius: 6px;
  }
</style>
