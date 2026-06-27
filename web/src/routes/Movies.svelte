<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Movie } from '../api/types';

  let movies: Movie[] = [];
  let error = '';
  onMount(async () => {
    try {
      const res = await api.get<ListResponse<Movie>>('/movies', { limit: 100 });
      movies = res.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

<h1>Фильмы</h1>
{#if error}<p class="err">{error}</p>{/if}
<ul class="grid">
  {#each movies as m}
    <li>
      <a href={'#/video/movies/' + m.id}
        >{m.title}{#if m.year}
          ({m.year}){/if}</a
      >
    </li>
  {/each}
</ul>

<style>
  .err {
    color: var(--danger);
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
