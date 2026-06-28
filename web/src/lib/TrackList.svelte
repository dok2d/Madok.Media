<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import { api } from '../api/client';
  import type { Track } from '../api/types';
  import { engine } from '../audio/engine';

  export let tracks: Track[];
  // context lets dislike physically remove a track from a playlist (scenario B).
  export let context: { type: 'playlist' | 'favorites' | 'catalog'; id?: string } = { type: 'catalog' };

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
</script>

{#if tracks.length === 0}
  <p class="muted">Здесь пока ничего нет.</p>
{:else}
  <table class="tl">
    <tbody>
      {#each tracks as t, i (t.id)}
        <tr>
          <td class="num"
            ><button class="link" on:click={() => play(i)} aria-label="Воспроизвести">▶</button></td
          >
          <td class="title"
            ><button class="link titlelink" on:click={() => play(i)}>{t.title}</button></td
          >
          <td class="muted">
            {#if t.artist_id}<a href={'#/music/artists/' + t.artist_id}>{t.artist_name ?? ''}</a
              >{:else}{t.artist_name ?? ''}{/if}
          </td>
          <td class="muted">
            {#if t.album_id}<a href={'#/music/albums/' + t.album_id}>{t.album_title ?? ''}</a
              >{:else}{t.album_title ?? ''}{/if}
          </td>
          <td class="muted dur">{fmt(t.duration_seconds)}</td>
          <td class="actions">
            <button class="link" on:click={() => toggleMenu(t.id)} aria-label="Действия">⋯</button>
            {#if openMenu === t.id}
              <div class="menu card">
                <button on:click={() => play(i)}>Воспроизвести</button>
                <button on:click={() => addQueue(t)}>В очередь</button>
                <button on:click={() => playNext(t)}>После текущего</button>
                <button on:click={() => like(t)}>Лайк</button>
                <button class="danger" on:click={() => dislike(t)}>Дизлайк</button>
                {#if t.album_id}<a href={'#/music/albums/' + t.album_id}>К альбому</a>{/if}
                {#if playlists.length}
                  <div class="sep">В плейлист:</div>
                  {#each playlists as p}<button on:click={() => addToPlaylist(t, p.id)}>{p.name}</button
                    >{/each}
                {/if}
              </div>
            {/if}
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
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
  .dur {
    text-align: right;
    width: 4rem;
  }
  .actions {
    position: relative;
    width: 2rem;
  }
  .muted {
    color: var(--text-secondary);
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
  }
  .titlelink {
    padding: 0;
    text-align: left;
    color: var(--text-primary);
    font: inherit;
  }
  .titlelink:hover {
    color: var(--accent);
    text-decoration: underline;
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
