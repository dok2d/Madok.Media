<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Track } from '../api/types';
  import { engine } from '../audio/engine';
  import TrackList from '../lib/TrackList.svelte';
  import Pager from '../lib/Pager.svelte';
  import Icon from '../lib/Icon.svelte';

  const LIMIT = 100;
  let tracks: Track[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  let loading = true;

  async function load() {
    loading = true;
    try {
      const res = await api.get<ListResponse<Track>>('/favorites/tracks', {
        limit: LIMIT,
        offset: page * LIMIT,
      });
      tracks = res.data ?? [];
      total = res.total ?? 0;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }
  onMount(load);
</script>

<h1>Избранное</h1>
{#if error}<p class="err">{error}</p>{/if}
<div class="bar">
  <button class="primary" on:click={() => engine.playQueue(tracks, 0)} disabled={!tracks.length}
    ><Icon name="play" size={14} /> Воспроизвести всё</button
  >
  <button on:click={() => engine.appendToQueue(tracks)} disabled={!tracks.length}>В очередь</button>
</div>
{#if loading}
  <p class="muted">Загрузка…</p>
{:else}
  <TrackList {tracks} context={{ type: 'favorites' }} on:changed={load} />
  <Pager {page} limit={LIMIT} {total} on:page={onPage} />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .bar {
    display: flex;
    gap: 0.5rem;
    margin-bottom: 1rem;
  }
</style>
