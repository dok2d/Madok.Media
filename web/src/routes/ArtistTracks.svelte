<script lang="ts">
  // All tracks of one artist: endless scroll (an IntersectionObserver sentinel
  // pulls the next page when the list bottom becomes visible). The artist page
  // itself only previews the top of this list.
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Track } from '../api/types';
  import TrackList from '../lib/TrackList.svelte';
  import Crumbs from '../lib/Crumbs.svelte';
  import Icon from '../lib/Icon.svelte';
  import { engine } from '../audio/engine';

  export let params: { id?: string } = {};

  const PAGE = 100;
  let tracks: Track[] = [];
  let total = 0;
  let artistName = '';
  let loading = false;
  let error = '';
  let sentinel: HTMLElement;

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    tracks = [];
    total = 0;
    void loadMore(params.id);
  }

  async function loadMore(id: string) {
    if (loading) return;
    loading = true;
    try {
      const r = await api.get<{ data: Track[]; total: number; artist_name: string }>(
        `/artists/${id}/tracks`,
        { limit: PAGE, offset: tracks.length },
      );
      if (id !== loadedId) return;
      tracks = [...tracks, ...(r.data ?? [])];
      total = r.total ?? tracks.length;
      artistName = r.artist_name ?? '';
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    const io = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting) && !loading && tracks.length < total && loadedId)
        void loadMore(loadedId);
    });
    io.observe(sentinel);
    return () => io.disconnect();
  });
</script>

<Crumbs
  items={[
    { title: 'Исполнители', href: '#/music/artists' },
    { title: artistName || '…', href: '#/music/artists/' + (params.id ?? '') },
  ]}
  current="Все треки"
/>
<div class="head">
  <h1>Треки {#if artistName}— {artistName}{/if} {#if total}<span class="count">{total}</span>{/if}</h1>
  <div class="actions">
    <button class="primary" on:click={() => engine.playQueue(tracks, 0)} disabled={!tracks.length}
      ><Icon name="play" size={14} /> Слушать</button
    >
    <button on:click={() => engine.appendToQueue(tracks)} disabled={!tracks.length}>В очередь</button>
  </div>
</div>
<p class="ordhint muted">Сначала самые прослушиваемые; не прослушанное — от новых альбомов к старым.</p>
{#if error}<p class="err">{error}</p>{/if}

<TrackList {tracks} compact />
{#if loading}<p class="muted">Загрузка…</p>{/if}
<div bind:this={sentinel} class="sentinel" aria-hidden="true"></div>

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
  .count {
    font-size: var(--fs-sm);
    font-weight: 400;
    color: var(--text-secondary);
    margin-left: 0.35rem;
  }
  .actions {
    display: flex;
    gap: var(--space-2);
  }
  .actions .primary {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
  .ordhint {
    margin: 0 0 var(--space-3);
    font-size: var(--fs-xs);
  }
  .sentinel {
    height: 1px;
  }
</style>
