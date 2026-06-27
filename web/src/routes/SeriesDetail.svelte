<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Series } from '../api/types';

  export let params: { id?: string } = {};
  let series: Series | null = null;
  let seasons: { number: number }[] = [];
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
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if series}
  <h1>{series.title}</h1>
  {#if series.description}<p class="muted">{series.description}</p>{/if}
  <h2>Сезоны</h2>
  <ul>
    {#each seasons as s}<li>Сезон {s.number}</li>{/each}
  </ul>
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
</style>
