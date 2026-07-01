<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import { confirmModal } from './modal';
  import { clickOutside } from './clickOutside';
  import { api } from '../api/client';
  import type { Track } from '../api/types';
  import { engine } from '../audio/engine';
  import { user } from '../stores/auth';
  import EditModal from './EditModal.svelte';
  import FileInfoModal from './FileInfoModal.svelte';
  import ArtistLinks from './ArtistLinks.svelte';

  $: isAdmin = $user?.role === 'admin';
  let editing: Track | null = null;
  let info: { title: string; fields: { name: string; value: string }[] } | null = null;

  async function showInfo(t: Track) {
    openMenu = null;
    try {
      info = await api.get(`/admin/tracks/${t.id}/info`);
    } catch (e) {
      info = { title: t.title, fields: [{ name: 'error', value: (e as Error).message }] };
    }
  }

  export let tracks: Track[];
  // context lets dislike physically remove a track from a playlist (scenario B).
  export let context: { type: 'playlist' | 'favorites' | 'catalog'; id?: string } = { type: 'catalog' };
  // highlight: id of a track to softly highlight (e.g. opened from the player).
  export let highlight = '';
  // compact: queue/playlist style — cover thumb instead of number, artist inline
  // after the title, no album column. This is the standard list format across
  // the app; pass compact={false} for the legacy column layout.
  export let compact = true;

  const dispatch = createEventDispatcher<{ changed: void }>();
  let openMenu: string | null = null;
  let playlists: { id: string; name: string }[] = [];
  let playlistsLoaded = false;

  function fmt(sec?: number): string {
    if (!sec) return '';
    const m = Math.floor(sec / 60);
    const s = Math.floor(sec % 60)
      .toString()
      .padStart(2, '0');
    return `${m}:${s}`;
  }

  function toggleMenu(id: string) {
    openMenu = openMenu === id ? null : id;
    if (openMenu && !playlistsLoaded) void loadPlaylists();
  }

  async function loadPlaylists() {
    playlistsLoaded = true;
    try {
      const res = await api.get<{ data: { id: string; name: string }[] }>('/playlists');
      playlists = res.data ?? [];
    } catch {
      playlists = [];
    }
  }

  function play(i: number) {
    void engine.playQueue(tracks, i);
    openMenu = null;
  }
  function addQueue(t: Track) {
    void engine.appendToQueue([t]);
    openMenu = null;
  }
  function playNext(t: Track) {
    void engine.playNextInQueue(t);
    openMenu = null;
  }
  async function like(t: Track) {
    await api.post(`/favorites/tracks/${t.id}`);
    openMenu = null;
  }
  async function dislike(t: Track) {
    await api.post(`/dislikes/tracks/${t.id}`);
    if (context.type === 'playlist' && context.id) {
      try {
        await api.del(`/playlists/${context.id}/tracks/${t.id}`);
      } catch {
        /* playlist track-removal lands in stage 11 */
      }
    }
    tracks = tracks.filter((x) => x.id !== t.id); // optimistic local removal
    openMenu = null;
    dispatch('changed');
  }
  async function addToPlaylist(t: Track, playlistId: string) {
    try {
      await api.post(`/playlists/${playlistId}/tracks`, { track_id: t.id });
    } catch {
      /* stage 11 */
    }
    openMenu = null;
  }

  // Create a new playlist inline, then add the track to it.
  let creatingFor: Track | null = null;
  function startCreatePlaylist(t: Track) {
    creatingFor = t;
    openMenu = null;
  }
  async function createAndAdd(e: CustomEvent<Record<string, string | number>>) {
    const name = String(e.detail.name ?? '').trim();
    const t = creatingFor;
    creatingFor = null;
    if (!name || !t) return;
    try {
      const res = await api.post<{ id: string }>('/playlists', { name });
      await api.post(`/playlists/${res.id}/tracks`, { track_id: t.id });
      playlistsLoaded = false; // refresh the cached list next open
    } catch {
      /* ignore */
    }
  }

  function startEdit(t: Track) {
    editing = t;
    openMenu = null;
  }
  async function saveEdit(e: CustomEvent<Record<string, string | number>>) {
    if (!editing) return;
    const v = e.detail;
    await api.put(`/admin/tracks/${editing.id}`, {
      title: String(v.title ?? ''),
      artist: String(v.artist ?? ''),
      album: String(v.album ?? ''),
      year: Number(v.year) || 0,
      track_no: Number(v.track_no) || 0,
      disc_no: Number(v.disc_no) || 0,
    });
    // reflect locally
    tracks = tracks.map((x) =>
      x.id === editing!.id
        ? {
            ...x,
            title: String(v.title ?? x.title),
            artist_name: String(v.artist ?? x.artist_name),
            album_title: String(v.album ?? x.album_title),
          }
        : x,
    );
    editing = null;
    dispatch('changed');
  }
  async function adminDelete(t: Track) {
    if (!(await confirmModal(`Удалить трек «${t.title}» из базы? (мягкое удаление, файл не трогается)`, { ok: 'Удалить', danger: true }))) return;
    await api.del(`/admin/tracks/${t.id}`);
    tracks = tracks.filter((x) => x.id !== t.id);
    openMenu = null;
    dispatch('changed');
  }
</script>

{#if tracks.length === 0}
  <p class="muted">Здесь пока ничего нет.</p>
{:else}
  <table class="tl">
    <tbody>
      {#each tracks as t, i (t.id)}
        <tr id={'track-' + t.id} class:hl={t.id === highlight}>
          {#if compact}
            <td class="cov">
              <button class="covbtn" on:click={() => play(i)} aria-label="Воспроизвести">
                {#if t.album_id}<img src={`/api/v1/covers/${t.album_id}?size=128`} alt="" loading="lazy" />
                {:else}<span class="ph">▶</span>{/if}
              </button>
            </td>
            <td class="title">
              {#if t.album_id}
                <a class="titlelink" href={`#/music/albums/${t.album_id}?track=${t.id}`}>{t.title}</a>
              {:else}{t.title}{/if}{#if t.artist_name || t.artists?.length}<span class="inlineartist">
                  — <ArtistLinks artists={t.artists} artistId={t.artist_id} artistName={t.artist_name} /></span
                >{/if}
            </td>
          {:else}
            <td class="num"
              ><button class="link" on:click={() => play(i)} aria-label="Воспроизвести">▶</button></td
            >
            <td class="title">
              {#if t.album_id}
                <a class="titlelink" href={`#/music/albums/${t.album_id}?track=${t.id}`}>{t.title}</a>
              {:else}{t.title}{/if}
            </td>
            <td class="muted">
              <ArtistLinks artists={t.artists} artistId={t.artist_id} artistName={t.artist_name} />
            </td>
            <td class="muted col-album">
              {#if t.album_id}<a href={'#/music/albums/' + t.album_id}>{t.album_title ?? ''}</a
                >{:else}{t.album_title ?? ''}{/if}
            </td>
          {/if}
          <td class="muted dur">{fmt(t.duration_seconds)}</td>
          <td class="actions">
            <button class="link" on:click={() => toggleMenu(t.id)} aria-label="Действия">⋯</button>
            {#if openMenu === t.id}
              <div class="menu card" use:clickOutside={() => (openMenu = null)}>
                <button on:click={() => play(i)}>Воспроизвести</button>
                <button on:click={() => addQueue(t)}>В очередь</button>
                <button on:click={() => playNext(t)}>После текущего</button>
                <button on:click={() => like(t)}>Лайк</button>
                <button class="danger" on:click={() => dislike(t)}>Дизлайк</button>
                <button on:click={() => { api.download(`/audio/download/${t.id}`); openMenu = null; }}
                  >Скачать</button
                >
                {#if t.album_id}<a href={'#/music/albums/' + t.album_id}>К альбому</a>{/if}
                {#if isAdmin}
                  <div class="sep">Админ:</div>
                  <button on:click={() => showInfo(t)}>О файле</button>
                  <button on:click={() => startEdit(t)}>Редактировать</button>
                  <button class="danger" on:click={() => adminDelete(t)}>Удалить из базы</button>
                {/if}
                <div class="sep">В плейлист:</div>
                {#each playlists as p}<button on:click={() => addToPlaylist(t, p.id)}>{p.name}</button
                  >{/each}
                <button on:click={() => startCreatePlaylist(t)}>+ Добавить плейлист</button>
              </div>
            {/if}
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
{/if}

{#if creatingFor}
  <EditModal
    title="Новый плейлист"
    fields={[{ key: 'name', label: 'Название', value: '' }]}
    on:save={createAndAdd}
    on:close={() => (creatingFor = null)}
  />
{/if}

{#if editing}
  <EditModal
    title="Редактирование трека"
    fields={[
      { key: 'title', label: 'Название', value: editing.title ?? '' },
      { key: 'artist', label: 'Исполнитель', value: editing.artist_name ?? '' },
      { key: 'album', label: 'Альбом', value: editing.album_title ?? '' },
      { key: 'year', label: 'Год', value: editing.year ?? 0, type: 'number' },
      { key: 'track_no', label: '№ трека', value: editing.track_no ?? 0, type: 'number' },
      { key: 'disc_no', label: '№ диска', value: editing.disc_no ?? 0, type: 'number' },
    ]}
    on:save={saveEdit}
    on:close={() => (editing = null)}
  />
{/if}

{#if info}
  <FileInfoModal title={info.title} fields={info.fields} on:close={() => (info = null)} />
{/if}

<style>
  .tl {
    width: 100%;
    border-collapse: collapse;
  }
  .tl td {
    padding: 0.35rem 0.5rem;
    border-bottom: 1px solid var(--border);
  }
  .num {
    width: 2rem;
  }
  .cov {
    width: 48px;
  }
  .covbtn {
    border: none;
    background: none;
    padding: 0;
    cursor: pointer;
    width: 40px;
    height: 40px;
    display: block;
  }
  .covbtn img {
    width: 40px;
    height: 40px;
    border-radius: 4px;
    object-fit: cover;
  }
  .covbtn .ph {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 40px;
    height: 40px;
    border-radius: 4px;
    background: var(--bg-secondary);
    color: var(--text-secondary);
  }
  .inlineartist {
    color: var(--text-secondary);
  }
  .dur {
    text-align: right;
    width: 4rem;
  }
  .actions {
    position: relative;
    width: 2.5rem;
    text-align: right;
  }
  .actions .link {
    padding: 0.3rem 0.4rem;
    font-size: 1.1rem;
    line-height: 1;
  }
  .muted {
    color: var(--text-secondary);
  }
  /* Narrow screens / TV: drop the album column so the table never overflows. */
  @media (max-width: 640px) {
    .col-album {
      display: none;
    }
    .tl td {
      padding: 0.45rem 0.4rem;
    }
    .dur {
      width: 3rem;
    }
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
  }
  .titlelink {
    color: var(--text-primary);
    text-decoration: none;
  }
  .titlelink:hover {
    color: var(--accent);
    text-decoration: underline;
  }
  tr.hl {
    background: color-mix(in srgb, var(--accent) 18%, transparent);
  }
  .tl td a:hover {
    text-decoration: underline;
  }
  .menu {
    position: absolute;
    right: 0;
    top: 100%;
    z-index: 10;
    display: flex;
    flex-direction: column;
    min-width: 180px;
    padding: 0.25rem;
  }
  .menu button,
  .menu a {
    text-align: left;
    background: none;
    border: none;
    padding: 0.4rem 0.5rem;
    color: var(--text-primary);
    cursor: pointer;
    border-radius: 4px;
  }
  .menu button:hover,
  .menu a:hover {
    background: var(--bg-secondary);
  }
  .menu .danger {
    color: var(--danger);
  }
  .sep {
    font-size: 0.75rem;
    color: var(--text-secondary);
    padding: 0.35rem 0.5rem 0.1rem;
  }
</style>
