<script lang="ts">
  import { onMount } from 'svelte';
  import { push } from 'svelte-spa-router';
  import { api } from '../api/client';
  import type { Album, Track } from '../api/types';
  import { engine } from '../audio/engine';
  import TrackList from '../lib/TrackList.svelte';
  import AlbumCard from '../lib/AlbumCard.svelte';
  import Icon from '../lib/Icon.svelte';
  import { confirmModal, promptModal } from '../lib/modal';
  import { user } from '../stores/auth';

  export let params: { id?: string } = {};

  let genre: { id: string; name: string } | null = null;
  let albums: Album[] = [];
  let albumsTotal = 0;
  let tracks: Track[] = [];
  let tracksTotal = 0;
  let moreLoading = false;
  let sentinel: HTMLElement;
  let error = '';
  $: isAdmin = $user?.role === 'admin';

  async function rename() {
    if (!genre) return;
    const name = await promptModal('Название жанра', genre.name);
    if (name == null || !name.trim()) return;
    await api.put(`/admin/genres/${genre.id}`, { name: name.trim() });
    genre = { ...genre, name: name.trim() };
  }
  async function remove() {
    if (!genre) return;
    if (!(await confirmModal(`Удалить жанр «${genre.name}»? Треки/альбомы останутся без жанра.`, { ok: 'Удалить', danger: true }))) return;
    await api.del(`/admin/genres/${genre.id}`);
    push('/music/genres');
  }

  // Load on param change (router reuses the component for genre → genre nav).
  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }
  async function load(id: string) {
    error = '';
    try {
      const res = await api.get<{
        genre: typeof genre;
        albums: Album[];
        albums_total: number;
        tracks: Track[];
        tracks_total: number;
      }>('/genres/' + id);
      if (id !== loadedId) return;
      genre = res.genre;
      albums = res.albums ?? [];
      albumsTotal = res.albums_total ?? albums.length;
      tracks = res.tracks ?? [];
      tracksTotal = res.tracks_total ?? tracks.length;
    } catch (e) {
      error = (e as Error).message;
    }
  }

  // Endless scroll: pull the next 100 tracks when the list bottom shows up.
  async function loadMore(id: string) {
    if (moreLoading || tracks.length >= tracksTotal) return;
    moreLoading = true;
    try {
      const r = await api.get<{ data: Track[]; total: number }>(`/genres/${id}/tracks`, {
        offset: tracks.length,
      });
      if (id !== loadedId) return;
      tracks = [...tracks, ...(r.data ?? [])];
      tracksTotal = r.total ?? tracksTotal;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      moreLoading = false;
    }
  }
  onMount(() => {
    const io = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting) && loadedId) void loadMore(loadedId);
    });
    io.observe(sentinel);
    return () => io.disconnect();
  });
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if genre}
  <h1>{genre.name}</h1>
  <div class="actions">
    <button class="primary" on:click={() => engine.playQueue(tracks, 0)} disabled={!tracks.length}
      ><Icon name="play" size={14} /> Воспроизвести всё</button
    >
    {#if isAdmin}
      <button on:click={rename}>Переименовать</button>
      <button class="danger" on:click={remove}>Удалить</button>
    {/if}
    <button on:click={() => engine.appendToQueue(tracks)} disabled={!tracks.length}>В очередь</button>
  </div>

  {#if albums.length}
    <h2>
      Альбомы
      {#if albumsTotal > albums.length}
        <a class="alllink" href={'#/music/albums?genre_id=' + genre.id}>Все альбомы ({albumsTotal}) →</a>
      {/if}
    </h2>
    <div class="grid">
      {#each albums as a (a.id)}
        <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
      {/each}
    </div>
  {/if}

  {#if tracks.length}
    <h2>Треки {#if tracksTotal > tracks.length}<span class="tcount muted">{tracks.length} из {tracksTotal}</span>{/if}</h2>
    <TrackList {tracks} />
    {#if moreLoading}<p class="muted">Загрузка…</p>{/if}
  {/if}
{/if}
<div bind:this={sentinel} class="sentinel" aria-hidden="true"></div>

<style>
  .danger {
    color: var(--danger);
  }
  .err {
    color: var(--danger);
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    margin: 0.5rem 0 1rem;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: 1rem;
  }
  .alllink {
    font-size: var(--fs-sm);
    font-weight: 400;
    margin-left: var(--space-3);
    color: var(--text-secondary);
  }
  .alllink:hover {
    color: var(--accent);
  }
  .tcount {
    font-size: var(--fs-sm);
    font-weight: 400;
  }
  .sentinel {
    height: 1px;
  }
</style>
