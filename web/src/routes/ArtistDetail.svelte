<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Album, Artist } from '../api/types';
  import AlbumCard from '../lib/AlbumCard.svelte';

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
  <div class="grid">
    {#each albums as a (a.id)}
      <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} />
    {/each}
  </div>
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
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: 1rem;
  }
</style>
