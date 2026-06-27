<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Movie } from '../api/types';

  export let params: { id?: string } = {};
  let movie: Movie | null = null;
  let error = '';
  onMount(async () => {
    try {
      movie = await api.get<Movie>('/movies/' + params.id);
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if movie}
  <h1>
    {movie.title}{#if movie.year}
      ({movie.year}){/if}
  </h1>
  {#if movie.description}<p class="muted">{movie.description}</p>{/if}
  <p class="muted">Плеер видео — этап 09.</p>
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
</style>
