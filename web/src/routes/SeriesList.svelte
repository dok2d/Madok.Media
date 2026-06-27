<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Series } from '../api/types';

  let series: Series[] = [];
  let error = '';
  onMount(async () => {
    try {
      const res = await api.get<ListResponse<Series>>('/series', { limit: 100 });
      series = res.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

<h1>Сериалы</h1>
{#if error}<p class="err">{error}</p>{/if}
<ul class="grid">
  {#each series as s}
    <li><a href={'#/video/series/' + s.id}>{s.title}</a></li>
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
