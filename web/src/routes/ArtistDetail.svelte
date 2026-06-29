<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Album, Artist, Track } from '../api/types';
  import AlbumCard from '../lib/AlbumCard.svelte';
  import TrackList from '../lib/TrackList.svelte';

  export let params: { id?: string } = {};

  let artist: Artist | null = null;
  let albums: Album[] = [];
  let tracks: Track[] = [];
  let error = '';

  onMount(async () => {
    try {
      const res = await api.get<{ artist: Artist; albums: Album[]; tracks: Track[] }>(
        '/artists/' + params.id,
      );
      artist = res.artist;
      albums = res.albums ?? [];
      tracks = res.tracks ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if artist}
  <h1>{artist.name}</h1>
  {#if artist.bio}<p class="muted">{artist.bio}</p>{/if}
  {#if albums.length}
    <h2>Альбомы</h2>
    <div class="grid">
      {#each albums as a (a.id)}
        <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} />
      {/each}
    </div>
  {/if}
  {#if tracks.length}
    <h2>Треки</h2>
    <TrackList {tracks} compact />
  {/if}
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
