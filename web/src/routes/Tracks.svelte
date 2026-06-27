<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Track } from '../api/types';
  import { playQueue } from '../stores/player';

  let tracks: Track[] = [];
  let error = '';

  onMount(async () => {
    try {
      const res = await api.get<ListResponse<Track>>('/tracks', { limit: 100 });
      tracks = res.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

<h1>Треки</h1>
{#if error}<p class="err">{error}</p>{/if}
<table>
  <tbody>
    {#each tracks as t, i}
      <tr>
        <td><button class="link" on:click={() => playQueue(tracks, i)}>▶</button></td>
        <td>{t.title}</td>
        <td class="muted">{t.artist_name ?? ''}</td>
        <td class="muted">{t.album_title ?? ''}</td>
      </tr>
    {/each}
  </tbody>
</table>

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  td {
    padding: 0.35rem 0.5rem;
    border-bottom: 1px solid var(--border);
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
  }
</style>
