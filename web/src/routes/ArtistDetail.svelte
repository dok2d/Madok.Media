<script lang="ts">
  import { coverFallback } from '../lib/coverFallback';
  import { push } from 'svelte-spa-router';
  import { api } from '../api/client';
  import type { Album, Artist, Track } from '../api/types';
  import AlbumCard from '../lib/AlbumCard.svelte';
  import TrackList from '../lib/TrackList.svelte';
  import EditModal from '../lib/EditModal.svelte';
  import Icon from '../lib/Icon.svelte';
  import { confirmModal } from '../lib/modal';
  import { engine } from '../audio/engine';
  import { user } from '../stores/auth';

  export let params: { id?: string } = {};

  let artist: Artist | null = null;
  let albums: Album[] = [];
  let tracks: Track[] = [];
  let tracksTotal = 0;
  let moreLoading = false;
  let loading = false; // artist→artist navigation: dim old content, no unmount
  interface SimArtist {
    id: string;
    name: string;
    has_image: boolean;
    cover_album_id?: string;
  }
  let similar: SimArtist[] = [];
  let error = '';
  $: isAdmin = $user?.role === 'admin';
  let editing = false;

  // Artist like (favorite_artists).
  let liked = false;
  let likeBusy = false;
  async function refreshLiked(id: string) {
    try {
      liked = (await api.get<{ liked: boolean }>(`/favorites/artists/${id}`)).liked;
    } catch {
      liked = false;
    }
  }
  async function toggleLike() {
    if (!artist || likeBusy) return;
    likeBusy = true;
    try {
      if (liked) await api.del(`/favorites/artists/${artist.id}`);
      else await api.post(`/favorites/artists/${artist.id}`, {});
      liked = !liked;
    } finally {
      likeBusy = false;
    }
  }

  async function save(e: CustomEvent<Record<string, string | number>>) {
    if (!artist) return;
    const v = e.detail;
    await api.put(`/admin/artists/${artist.id}`, {
      name: String(v.name ?? ''),
      sort_name: String(v.sort_name ?? ''),
      bio: String(v.bio ?? ''),
    });
    artist = { ...artist, name: String(v.name ?? artist.name), bio: String(v.bio ?? '') };
    editing = false;
  }
  async function remove() {
    if (!artist) return;
    if (!(await confirmModal(`Удалить исполнителя «${artist.name}»? Треки/альбомы останутся без него.`, { ok: 'Удалить', danger: true }))) return;
    await api.del(`/admin/artists/${artist.id}`);
    push('/music/artists');
  }

  // Artist artwork: the cover of the most recent album stands in as ".art".
  $: artId = albums.length ? [...albums].sort((a, b) => (b.year ?? 0) - (a.year ?? 0))[0].id : '';

  // The router reuses this component when only :id changes (artist → artist
  // link), so load on param change, not onMount.
  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
    void refreshLiked(params.id);
  }
  async function load(id: string) {
    error = '';
    loading = true;
    window.scrollTo(0, 0);
    try {
      // Tracks come paged (first 100 + total) — a prolific artist no longer
      // ships thousands of rows on every similar-artist hop.
      const res = await api.get<{
        artist: Artist;
        albums: Album[];
        tracks: Track[];
        tracks_total: number;
      }>('/artists/' + id);
      if (id !== loadedId) return; // a newer navigation superseded this response
      artist = res.artist;
      albums = res.albums ?? [];
      tracks = res.tracks ?? [];
      tracksTotal = res.tracks_total ?? tracks.length;
      // Similar artists load independently — never block the page on them.
      api
        .get<{ data: SimArtist[] }>(`/artists/${id}/similar`)
        .then((r) => {
          if (id === loadedId) similar = r.data ?? [];
        })
        .catch(() => (similar = []));
    } catch (e) {
      error = (e as Error).message;
    } finally {
      if (id === loadedId) loading = false;
    }
  }
  async function loadMoreTracks() {
    if (moreLoading || !artist) return;
    moreLoading = true;
    try {
      const r = await api.get<{ data: Track[] }>(`/artists/${artist.id}/tracks`, {
        offset: tracks.length,
      });
      tracks = [...tracks, ...(r.data ?? [])];
    } catch (e) {
      error = (e as Error).message;
    } finally {
      moreLoading = false;
    }
  }
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if artist}
<div class="page" class:dim={loading}>
  <div class="hero">
    <div class="heroinner">
      {#if artist.has_image}
        <img class="art portrait" src={`/api/v1/covers/${artist.id}?size=512`} alt="" use:coverFallback={'artist'} />
      {:else if artId}
        <img class="art" src={`/api/v1/covers/${artId}?size=512`} alt="" use:coverFallback={'music'} />
      {:else}
        <span class="art letterart">{artist.name.charAt(0).toUpperCase()}</span>
      {/if}
      <div class="meta">
        <h1>
          {artist.name}
          <button
            class="icon like"
            class:on={liked}
            title={liked ? 'Убрать из избранного' : 'В избранное'}
            on:click={toggleLike}
            disabled={likeBusy}><Icon name="heart" size={20} /></button
          >
        </h1>
        <p class="stats muted">
          {albums.length ? `альбомов: ${albums.length} · ` : ''}треков: {tracksTotal}
        </p>
        {#if artist.bio}<p class="bio muted">{artist.bio}</p>{/if}
        <div class="heroactions">
          <button class="primary" on:click={() => engine.playQueue(tracks, 0)} disabled={!tracks.length}
            ><Icon name="play" size={14} /> Слушать</button
          >
          <button on:click={() => engine.appendToQueue(tracks)} disabled={!tracks.length}>В очередь</button>
          {#if isAdmin}
            <button on:click={() => (editing = true)}>Редактировать</button>
            <button class="danger" on:click={remove}>Удалить</button>
          {/if}
        </div>
      </div>
    </div>
    {#if similar.length}
      <div class="simstrip">
        <span class="simlbl muted">Похожие:</span>
        {#each similar as a (a.id)}
          <a class="sim" href={'#/music/artists/' + a.id}>
            <span class="simface">
              {#if a.has_image}
                <img src={`/api/v1/covers/${a.id}?size=128`} alt="" loading="lazy" use:coverFallback={'artist'} />
              {:else if a.cover_album_id}
                <img src={`/api/v1/covers/${a.cover_album_id}?size=128`} alt="" loading="lazy" use:coverFallback={'artist'} />
              {:else}
                <span class="simletter">{a.name.charAt(0).toUpperCase()}</span>
              {/if}
            </span>
            <span class="simname">{a.name}</span>
          </a>
        {/each}
      </div>
    {/if}
  </div>

  {#if editing && artist}
    <EditModal
      title="Редактирование исполнителя"
      fields={[
        { key: 'name', label: 'Имя', value: artist.name ?? '' },
        { key: 'sort_name', label: 'Имя для сортировки', value: artist.sort_name ?? '' },
        { key: 'bio', label: 'Био', value: artist.bio ?? '', type: 'textarea' },
      ]}
      on:save={save}
      on:close={() => (editing = false)}
    />
  {/if}
  {#if albums.length}
    <h2>Альбомы</h2>
    <div class="grid">
      {#each albums as a (a.id)}
        <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
      {/each}
    </div>
  {/if}
  {#if tracks.length}
    <h2>Треки {#if tracksTotal > tracks.length}<span class="tcount muted">{tracks.length} из {tracksTotal}</span>{/if}</h2>
    <p class="ordhint muted">Сначала самые прослушиваемые; не прослушанное — от новых альбомов к старым.</p>
    <TrackList {tracks} compact />
    {#if tracks.length < tracksTotal}
      <button class="more" on:click={loadMoreTracks} disabled={moreLoading}>
        {moreLoading ? 'Загрузка…' : `Показать ещё (${tracksTotal - tracks.length})`}
      </button>
    {/if}
  {/if}
</div>
{/if}

<style>
  .danger {
    color: var(--danger);
  }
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
  .hero {
    background: linear-gradient(
      145deg,
      color-mix(in srgb, var(--accent) 22%, var(--bg-elevated)),
      var(--bg-elevated) 65%
    );
    border-radius: var(--radius-lg);
    padding: var(--space-4) var(--space-5);
    box-shadow: var(--shadow-1);
    margin-bottom: var(--space-5);
  }
  .heroinner {
    display: flex;
    align-items: center;
    gap: var(--space-5);
  }
  @media (max-width: 600px) {
    .heroinner {
      flex-direction: column;
      align-items: flex-start;
      gap: var(--space-3);
    }
  }
  .meta {
    flex: 1;
    min-width: 0;
  }
  .meta h1 {
    margin: 0 0 var(--space-1);
  }
  .stats {
    margin: 0 0 var(--space-2);
    font-size: var(--fs-sm);
  }
  .bio {
    margin: 0 0 var(--space-3);
    font-size: var(--fs-sm);
    max-width: 64ch;
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .heroactions {
    display: flex;
    gap: var(--space-2);
    flex-wrap: wrap;
  }
  .heroactions .primary {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
  .art {
    width: 140px;
    height: 140px;
    border-radius: var(--radius-md);
    object-fit: cover;
    flex: 0 0 auto;
  }
  .art.portrait {
    border-radius: var(--radius-pill);
    box-shadow: var(--shadow-2);
  }
  .letterart {
    display: grid;
    place-items: center;
    border-radius: var(--radius-pill);
    background: var(--bg-secondary);
    color: var(--text-secondary);
    font-size: 3rem;
    font-weight: var(--weight-bold);
  }
  .simstrip {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    overflow-x: auto;
    margin-top: var(--space-4);
    padding-top: var(--space-3);
    border-top: 1px solid color-mix(in srgb, var(--border) 60%, transparent);
  }
  .simlbl {
    flex: 0 0 auto;
    font-size: var(--fs-sm);
  }
  .ordhint {
    margin: -0.35rem 0 var(--space-2);
    font-size: var(--fs-xs);
  }
  .sim {
    flex: 0 0 auto;
    width: 76px;
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    color: var(--text-primary);
    text-decoration: none;
  }
  .simface {
    width: 56px;
    height: 56px;
    border-radius: var(--radius-pill);
    overflow: hidden;
    background: var(--bg-secondary);
    display: grid;
    place-items: center;
    box-shadow: var(--shadow-1);
  }
  .simface img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .simletter {
    font-size: var(--fs-lg);
    font-weight: var(--weight-bold);
    color: var(--text-secondary);
  }
  .simname {
    margin-top: 0.35rem;
    font-size: var(--fs-xs);
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .sim:hover .simname {
    color: var(--accent);
  }
  h1 .like {
    background: none;
    border: none;
    padding: 0.3rem;
    vertical-align: middle;
    color: var(--text-secondary);
  }
  h1 .like.on {
    color: var(--danger);
  }
  h1 .like:hover {
    color: var(--danger);
  }
  .page {
    transition: opacity 0.15s ease;
  }
  .page.dim {
    opacity: 0.55;
    pointer-events: none;
  }
  .tcount {
    font-size: var(--fs-sm);
    font-weight: 400;
  }
  .more {
    margin: var(--space-3) 0;
  }
</style>
