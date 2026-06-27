<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Album, Track } from '../api/types';
  import { playQueue } from '../stores/player';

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
  <h1>{album.title}</h1>
  <p class="muted">
    {album.artist_name ?? ''}{#if album.year}
      · {album.year}{/if}
  </p>
  <button class="primary" on:click={() => playQueue(tracks, 0)} disabled={!tracks.length}>▶ Слушать</button>
  <ol>
    {#each tracks as t, i}
      <li><button class="link" on:click={() => playQueue(tracks, i)}>{t.title}</button></li>
    {/each}
  </ol>
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .link {
    border: none;
    background: none;
    color: var(--text-primary);
    cursor: pointer;
  }
</style>
