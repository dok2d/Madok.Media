<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Album, Track } from '../api/types';
  import { engine } from '../audio/engine';
  import TrackList from '../lib/TrackList.svelte';

  export let params: { id?: string } = {};

  let genre: { id: string; name: string } | null = null;
  let albums: Album[] = [];
  let tracks: Track[] = [];
  let error = '';

  onMount(async () => {
    try {
      const res = await api.get<{ genre: typeof genre; albums: Album[]; tracks: Track[] }>(
        '/genres/' + params.id,
      );
      genre = res.genre;
      albums = res.albums ?? [];
      tracks = res.tracks ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if genre}
  <h1>{genre.name}</h1>
  <div class="actions">
    <button class="primary" on:click={() => engine.playQueue(tracks, 0)} disabled={!tracks.length}
      >▶ Воспроизвести всё</button
    >
    <button on:click={() => engine.appendToQueue(tracks)} disabled={!tracks.length}>В очередь</button>
  </div>

  {#if albums.length}
    <h2>Альбомы</h2>
    <ul class="grid">
      {#each albums as a}
        <li>
          <a href={'#/music/albums/' + a.id}>{a.title}</a><br />
          {#if a.artist_id}<a class="muted" href={'#/music/artists/' + a.artist_id}
              >{a.artist_name ?? ''}</a
            >{:else}<span class="muted">{a.artist_name ?? ''}</span>{/if}
        </li>
      {/each}
    </ul>
  {/if}

  {#if tracks.length}
    <h2>Треки</h2>
    <TrackList {tracks} />
  {/if}
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    margin: 0.5rem 0 1rem;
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
