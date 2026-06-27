<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Artist } from '../api/types';

  let artists: Artist[] = [];
  let error = '';
  onMount(async () => {
    try {
      const res = await api.get<ListResponse<Artist>>('/artists', { limit: 100, sort: 'name' });
      artists = res.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

<h1>Исполнители</h1>
{#if error}<p class="err">{error}</p>{/if}
<ul class="grid">
  {#each artists as a}
    <li><a href={'#/music/artists/' + a.id}>{a.name}</a></li>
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
