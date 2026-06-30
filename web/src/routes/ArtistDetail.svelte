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

  // Artist artwork: the cover of the most recent album stands in as ".art".
  $: artId = albums.length ? [...albums].sort((a, b) => (b.year ?? 0) - (a.year ?? 0))[0].id : '';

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
  <div class="header">
    <div class="meta">
      <h1>{artist.name}</h1>
      {#if artist.bio}<p class="muted">{artist.bio}</p>{/if}
    </div>
    {#if artId}
      <img class="art" src={`/api/v1/covers/${artId}?size=512`} alt="" />
    {/if}
  </div>
  {#if albums.length}
    <h2>Альбомы</h2>
    <div class="grid">
      {#each albums as a (a.id)}
        <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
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
  .header {
    display: flex;
    align-items: flex-start;
    gap: 1rem;
  }
  .meta {
    flex: 1;
    min-width: 0;
  }
  .art {
    width: 120px;
    height: 120px;
    border-radius: 8px;
    object-fit: cover;
    flex: 0 0 auto;
  }
</style>
