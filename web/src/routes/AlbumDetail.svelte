<script lang="ts">
  import { onMount } from 'svelte';
  import { confirmModal } from '../lib/modal';
  import { clickOutside } from '../lib/clickOutside';
  import { api } from '../api/client';
  import type { Album, Track } from '../api/types';
  import { engine } from '../audio/engine';
  import TrackList from '../lib/TrackList.svelte';
  import Icon from '../lib/Icon.svelte';
  import EditModal from '../lib/EditModal.svelte';
  import ArtistLinks from '../lib/ArtistLinks.svelte';
  import { user } from '../stores/auth';
  import { push, querystring } from 'svelte-spa-router';
  import { tick } from 'svelte';

  export let params: { id?: string } = {};

  let album: Album | null = null;
  let tracks: Track[] = [];
  let error = '';
  // ?track=<id> — softly highlight that track and scroll to it (no playback).
  $: highlight = new URLSearchParams($querystring).get('track') ?? '';
  $: if (highlight && tracks.length) void scrollToTrack(highlight);
  async function scrollToTrack(id: string) {
    await tick();
    document.getElementById('track-' + id)?.scrollIntoView({ block: 'center', behavior: 'smooth' });
  }
  $: isAdmin = $user?.role === 'admin';
  let editing = false;

  // "Add to playlist" menu
  let showPlMenu = false;
  let playlists: { id: string; name: string }[] = [];
  let plLoaded = false;
  async function togglePlMenu() {
    showPlMenu = !showPlMenu;
    if (showPlMenu && !plLoaded) {
      plLoaded = true;
      try {
        playlists = (await api.get<{ data: { id: string; name: string }[] }>('/playlists')).data ?? [];
      } catch {
        playlists = [];
      }
    }
  }
  async function addAllTo(plID: string) {
    // Single bulk request — the endpoint accepts track_ids; a POST per track
    // was N sequential round-trips for one click.
    try {
      await api.post(`/playlists/${plID}/tracks`, { track_ids: tracks.map((t) => t.id) });
    } catch {
      /* ignore */
    }
    showPlMenu = false;
  }
  // Create a new playlist inline, then add all album tracks to it.
  let creatingPl = false;
  function startCreatePl() {
    showPlMenu = false;
    creatingPl = true;
  }
  async function createPlAndAdd(e: CustomEvent<Record<string, string | number>>) {
    const name = String(e.detail.name ?? '').trim();
    creatingPl = false;
    if (!name) return;
    const res = await api.post<{ id: string }>('/playlists', { name });
    await addAllTo(res.id);
    plLoaded = false; // refresh next open
  }

  async function saveAlbum(e: CustomEvent<Record<string, string | number>>) {
    if (!album) return;
    const v = e.detail;
    await api.put(`/admin/albums/${album.id}`, {
      title: String(v.title ?? ''),
      year: Number(v.year) || 0,
      description: String(v.description ?? ''),
    });
    album = { ...album, title: String(v.title ?? album.title) };
    editing = false;
  }
  async function deleteAlbum() {
    if (!album) return;
    if (!(await confirmModal(`Удалить альбом «${album.title}»? Его треки будут скрыты из каталога.`, { ok: 'Удалить', danger: true }))) return;
    await api.del(`/admin/albums/${album.id}`);
    push('/music/albums');
  }

  // Load on param change (e.g. the player's album link while another album is
  // open) — the router reuses the component, so onMount alone goes stale.
  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }
  async function load(id: string) {
    error = '';
    try {
      const res = await api.get<{ album: Album; tracks: Track[] }>('/albums/' + id);
      if (id !== loadedId) return;
      album = res.album;
      tracks = res.tracks ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if album}
  <div class="header">
    {#if album.id}<img class="cover" src={`/api/v1/covers/${album.id}?size=512`} alt="" />{/if}
    <div>
      <h1>{album.title}</h1>
      <p class="muted">
        <ArtistLinks artists={album.artists} artistId={album.artist_id} artistName={album.artist_name} />{#if album.year}
          · {album.year}{/if}
      </p>
      <div class="actions">
        <button class="primary" on:click={() => engine.playQueue(tracks, 0)} disabled={!tracks.length}
          ><Icon name="play" size={14} /> Воспроизвести</button
        >
        <div class="plwrap">
          <button on:click={togglePlMenu} disabled={!tracks.length}>Ещё <Icon name="chevron-down" size={14} /></button>
          {#if showPlMenu}
            <div class="plmenu card" use:clickOutside={() => (showPlMenu = false)}>
              <button on:click={() => { engine.appendToQueue(tracks); showPlMenu = false; }}>В очередь</button>
              <button on:click={() => { album && api.download(`/albums/${album.id}/download`); showPlMenu = false; }}
                >Скачать</button
              >
              {#if isAdmin}
                <button on:click={() => { editing = true; showPlMenu = false; }}>Редактировать</button>
                <button class="danger" on:click={() => { showPlMenu = false; deleteAlbum(); }}>Удалить</button>
              {/if}
              <div class="sep">В плейлист:</div>
              {#each playlists as p}<button on:click={() => addAllTo(p.id)}>{p.name}</button>{/each}
              <button on:click={startCreatePl}>+ Добавить плейлист</button>
            </div>
          {/if}
        </div>
      </div>
    </div>
  </div>
  <TrackList {tracks} {highlight} />
{/if}

{#if editing && album}
  <EditModal
    title="Редактирование альбома"
    fields={[
      { key: 'title', label: 'Название', value: album.title ?? '' },
      { key: 'year', label: 'Год', value: album.year ?? 0, type: 'number' },
      { key: 'description', label: 'Описание', value: album.description ?? '' , type: 'textarea' },
    ]}
    on:save={saveAlbum}
    on:close={() => (editing = false)}
  />
{/if}

{#if creatingPl}
  <EditModal
    title="Новый плейлист"
    fields={[{ key: 'name', label: 'Название', value: '' }]}
    on:save={createPlAndAdd}
    on:close={() => (creatingPl = false)}
  />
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
  @media (max-width: 600px) {
    .header {
      flex-direction: column;
      align-items: flex-start;
    }
    .cover {
      width: 120px;
      height: 120px;
    }
  }
  .cover {
    width: 160px;
    height: 160px;
    border-radius: 8px;
    object-fit: cover;
    flex: 0 0 auto;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.5rem;
    flex-wrap: wrap;
  }
  .danger {
    color: var(--danger);
  }
  .plwrap {
    position: relative;
  }
  .plmenu {
    position: absolute;
    top: 100%;
    left: 0;
    z-index: 10;
    display: flex;
    flex-direction: column;
    min-width: 180px;
    padding: 0.25rem;
  }
  .plmenu button {
    text-align: left;
    background: none;
    border: none;
    padding: 0.4rem 0.5rem;
    color: var(--text-primary);
    cursor: pointer;
    border-radius: 4px;
  }
  .plmenu button:hover {
    background: var(--bg-secondary);
  }
  .plmenu .sep {
    font-size: 0.72rem;
    text-transform: uppercase;
    color: var(--text-secondary);
    padding: 0.35rem 0.5rem 0.15rem;
    border-top: 1px solid var(--border);
    margin-top: 0.15rem;
  }
  .plmenu .danger {
    color: var(--danger);
  }
</style>
