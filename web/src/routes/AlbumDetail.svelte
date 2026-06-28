<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Album, Track } from '../api/types';
  import { engine } from '../audio/engine';
  import TrackList from '../lib/TrackList.svelte';

  export let params: { id?: string } = {};

  let album: Album | null = null;
  let tracks: Track[] = [];
  let error = '';

  onMount(async () => {
    try {
      const res = await api.get<{ album: Album; tracks: Track[] }>('/albums/' + params.id);
      album = res.album;
      tracks = res.tracks ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if album}
  <div class="header">
    {#if album.id}<img class="cover" src={`/api/v1/covers/${album.id}?size=512`} alt="" />{/if}
    <div>
      <h1>{album.title}</h1>
      <p class="muted">
        {#if album.artist_id}<a href={'#/music/artists/' + album.artist_id}>{album.artist_name ?? ''}</a
          >{:else}{album.artist_name ?? ''}{/if}{#if album.year}
          · {album.year}{/if}
      </p>
      <div class="actions">
        <button class="primary" on:click={() => engine.playQueue(tracks, 0)} disabled={!tracks.length}
          >▶ Воспроизвести</button
        >
        <button on:click={() => engine.appendToQueue(tracks)} disabled={!tracks.length}>В очередь</button>
      </div>
    </div>
  </div>
  <TrackList {tracks} />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .header {
    display: flex;
    gap: 1rem;
    margin-bottom: 1rem;
    align-items: flex-end;
  }
  .cover {
    width: 160px;
    height: 160px;
    border-radius: 8px;
    object-fit: cover;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }
</style>
