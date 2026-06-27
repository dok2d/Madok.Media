<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Album, Artist } from '../api/types';

  export let params: { id?: string } = {};

  let artist: Artist | null = null;
  let albums: Album[] = [];
  let error = '';

  onMount(async () => {
    try {
      const res = await api.get<{ artist: Artist; albums: Album[] }>('/artists/' + params.id);
      artist = res.artist;
      albums = res.albums ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if artist}
  <h1>{artist.name}</h1>
  {#if artist.bio}<p class="muted">{artist.bio}</p>{/if}
  <h2>Альбомы</h2>
  <ul class="grid">
    {#each albums as a}<li><a href={'#/music/albums/' + a.id}>{a.title}</a></li>{/each}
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
