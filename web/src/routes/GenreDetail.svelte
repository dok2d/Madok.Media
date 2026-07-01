<script lang="ts">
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
  let tracks: Track[] = [];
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
      const res = await api.get<{ genre: typeof genre; albums: Album[]; tracks: Track[] }>(
        '/genres/' + id,
      );
      if (id !== loadedId) return;
      genre = res.genre;
      albums = res.albums ?? [];
      tracks = res.tracks ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }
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
    <h2>Альбомы</h2>
    <div class="grid">
      {#each albums as a (a.id)}
        <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
      {/each}
    </div>
  {/if}

  {#if tracks.length}
    <h2>Треки</h2>
    <TrackList {tracks} />
  {/if}
{/if}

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
</style>
