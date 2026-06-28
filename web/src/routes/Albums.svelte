<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Album } from '../api/types';

  let albums: Album[] = [];
  let error = '';
  onMount(async () => {
    try {
      const res = await api.get<ListResponse<Album>>('/albums', { limit: 100 });
      albums = res.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

<h1>Альбомы</h1>
{#if error}<p class="err">{error}</p>{/if}
<ul class="grid">
  {#each albums as a}
    <li>
      <a href={'#/music/albums/' + a.id}>{a.title}</a><br />
      {#if a.artist_id}<a class="muted" href={'#/music/artists/' + a.artist_id}>{a.artist_name ?? ''}</a
        >{:else}<span class="muted">{a.artist_name ?? ''}</span>{/if}
    </li>
  {/each}
</ul>

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
    font-size: 0.85rem;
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
