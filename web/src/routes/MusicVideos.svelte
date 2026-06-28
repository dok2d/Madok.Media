<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Movie } from '../api/types';

  let videos: Movie[] = [];
  let error = '';
  onMount(async () => {
    try {
      const res = await api.get<ListResponse<Movie>>('/music/videos', { limit: 100 });
      videos = res.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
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
