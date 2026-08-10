<script lang="ts">
  import { coverPlaceholder } from '../lib/coverFallback';
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import Menu from '../lib/Menu.svelte';
  import Icon from '../lib/Icon.svelte';

  interface Playlist {
    id: string;
    name: string;
    shared: boolean;
    is_smart: boolean;
    track_count: number;
    cover_path?: string;
    liked: boolean;
  }

  let playlists: Playlist[] = [];
  let error = '';
  let newName = '';
  let creating = false;

  // Import modal state
  let showImport = false;
  let importName = '';
  let importContent = '';
  let importFormat: 'txt' | 'm3u' = 'txt';
  let importResult: { matched: number; unmatched: string[] } | null = null;

  async function toggleLike(p: Playlist) {
    // Оптимистично: сердечко мгновенно, откат при ошибке.
    p.liked = !p.liked;
    playlists = playlists;
    try {
      if (p.liked) await api.post(`/playlists/${p.id}/like`);
      else await api.del(`/playlists/${p.id}/like`);
    } catch {
      p.liked = !p.liked;
      playlists = playlists;
    }
  }
  let openMenu: string | null = null;
  let view: 'grid' | 'list' = (localStorage.getItem('playlistsView') as 'grid' | 'list') || 'grid';
  function setView(v: 'grid' | 'list') {
    view = v;
    localStorage.setItem('playlistsView', v);
  }

  async function load() {
    try {
      playlists = (await api.get<{ data: Playlist[] }>('/playlists')).data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }

  // Drag-and-drop reordering; persisted immediately.
  let dragIndex = -1;
  function onDragStart(i: number) {
    dragIndex = i;
  }
  function onDrop(i: number) {
    if (dragIndex < 0 || dragIndex === i) return;
    const next = [...playlists];
    const [moved] = next.splice(dragIndex, 1);
    next.splice(i, 0, moved);
    playlists = next;
    dragIndex = -1;
    void api.patch('/users/me/playlist-order', { ids: playlists.map((p) => p.id) });
  }

  async function copyToMe(id: string) {
    openMenu = null;
    try {
      await api.post(`/playlists/${id}/copy`);
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }
  function downloadPl(id: string) {
    openMenu = null;
    api.download(`/playlists/${id}/download`);
  }

  async function create() {
    if (!newName.trim()) return;
    creating = true;
    try {
      await api.post('/playlists', { name: newName.trim() });
      newName = '';
      await load();
    } finally {
      creating = false;
    }
  }

  async function runImport() {
    importResult = null;
    const res = await api.post<{ matched: number; unmatched: string[]; playlist_id: string }>(
      '/playlists/import',
      {
        name: importName.trim() || 'Импорт',
        content: importContent,
        format: importFormat,
      },
    );
    importResult = { matched: res.matched, unmatched: res.unmatched ?? [] };
    await load();
  }

  onMount(load);
</script>

<div class="head">
  <h1>Плейлисты</h1>
  <div class="views">
    <button class:active={view === 'grid'} on:click={() => setView('grid')}><Icon name="grid" size={14} /> Плитка</button>
    <button class:active={view === 'list'} on:click={() => setView('list')}><Icon name="list" size={14} /> Список</button>
  </div>
</div>
{#if error}<p class="err">{error}</p>{/if}

<form class="create" on:submit|preventDefault={create}>
  <input placeholder="Новый плейлист" bind:value={newName} />
  <button class="primary" type="submit" disabled={creating}>Создать</button>
  <a class="btn" href="#/playlists/new-smart"><Icon name="sparkles" size={14} /> Smart</a>
  <button type="button" on:click={() => (showImport = !showImport)}>Импорт</button>
</form>

{#if showImport}
  <div class="card import">
    <input placeholder="Название" bind:value={importName} />
    <select bind:value={importFormat}>
      <option value="txt">txt</option>
      <option value="m3u">m3u</option>
    </select>
    <textarea rows="6" placeholder="Artist - Track по строкам, или пути" bind:value={importContent}
    ></textarea>
    <button class="primary" on:click={runImport}>Импортировать</button>
    {#if importResult}
      <p>Найдено: {importResult.matched}. Не найдено: {importResult.unmatched.length}</p>
      {#if importResult.unmatched.length}
        <ul>
          {#each importResult.unmatched as u}<li class="muted">{u}</li>{/each}
        </ul>
      {/if}
    {/if}
  </div>
{/if}

{#if playlists.length === 0}
  <p class="muted">Пока нет плейлистов.</p>
{:else}
  <p class="hint muted">Перетаскивайте, чтобы изменить порядок.</p>
  <div class="pls" class:grid={view === 'grid'} class:list={view === 'list'}>
    <!-- «Избранное» — виртуальный плейлист лайкнутых, всегда первым. -->
    <div class="pl" role="listitem">
      <a class="open" href="#/favorites/tracks">
        {#if view === 'grid'}
          <div class="art fav-art">
            <Icon name="heart" size={30} />
            <span class="title">Избранное</span>
          </div>
        {:else}
          <span class="grip fav-grip"><Icon name="heart" size={14} /></span>
          <span>Избранное</span>
          <span class="muted">лайкнутые треки</span>
        {/if}
      </a>
    </div>
    {#each playlists as p, i (p.id)}
      <div
        class="pl"
        draggable="true"
        on:dragstart={() => onDragStart(i)}
        on:dragover|preventDefault
        on:drop|preventDefault={() => onDrop(i)}
        role="listitem"
      >
        <a class="open" href={'#/playlists/' + p.id}>
          {#if view === 'grid'}
            <div
              class="art"
              style={p.cover_path ? `background-image:url('/api/v1/covers/${p.cover_path}?size=512'), url('${coverPlaceholder('playlist')}')` : ''}
            >
              <span class="title">{#if p.is_smart}<Icon name="sparkles" size={13} /> {/if}{p.name}</span>
            </div>
          {:else}
            <span class="grip">⠿</span>
            <span>{#if p.is_smart}<Icon name="sparkles" size={13} /> {/if}{p.name}</span>
            <span class="muted">{p.track_count} трек(ов)</span>
            {#if p.shared}<span class="badge">общий</span>{/if}
          {/if}
        </a>
        <span class="actions">
          <button
            class="link like"
            class:on={p.liked}
            title={p.liked ? 'Убрать лайк' : 'Лайк — треки плейлиста участвуют в подборках'}
            on:click={() => toggleLike(p)}
            aria-label="Лайк"><Icon name="heart" size={16} /></button
          >
          <button class="link" on:click={() => (openMenu = openMenu === p.id ? null : p.id)}
            aria-label="Действия"><Icon name="more" size={18} /></button
          >
          {#if openMenu === p.id}
            <Menu minWidth="160px" on:close={() => (openMenu = null)}>
              {#if p.shared}<button on:click={() => copyToMe(p.id)}>Добавить себе</button>{/if}
              <button on:click={() => downloadPl(p.id)}>Скачать</button>
            </Menu>
          {/if}
        </span>
      </div>
    {/each}
  </div>
{/if}

<style>
  .actions {
    position: relative;
    display: inline-block;
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
  }
  .create {
    display: flex;
    gap: 0.5rem;
    margin: 1rem 0;
    flex-wrap: wrap;
  }
  .create input {
    flex: 1;
    min-width: 10rem;
  }
  /* Make the "🪄 Smart" link look and sit like the sibling buttons. */
  .create .btn {
    display: inline-flex;
    align-items: center;
    padding: 0.4rem 0.8rem;
    border-radius: 6px;
    background: var(--bg-secondary);
    color: var(--text-primary);
    text-decoration: none;
  }
  .create .btn:hover {
    color: var(--accent);
  }
  .import {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    max-width: 480px;
    margin-bottom: 1rem;
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    flex-wrap: wrap;
  }
  .views button.active {
    background: var(--accent);
    color: var(--accent-text);
  }
  .hint {
    font-size: 0.8rem;
  }
  /* List view */
  .pls.list .pl {
    display: flex;
    gap: 0.75rem;
    align-items: center;
    padding: 0.5rem 0;
    border-bottom: 1px solid var(--border);
  }
  .pls.list .open {
    display: flex;
    gap: 0.75rem;
    align-items: center;
    flex: 1;
    text-decoration: none;
    color: inherit;
  }
  .grip {
    cursor: grab;
    color: var(--text-secondary);
  }
  /* Grid view */
  .pls.grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
    gap: 1rem;
  }
  .pls.grid .pl {
    position: relative;
  }
  .pls.grid .open {
    text-decoration: none;
  }
  .pls.grid .art {
    aspect-ratio: 1 / 1;
    border-radius: 8px;
    background: var(--bg-secondary);
    background-size: cover;
    background-position: center;
    display: flex;
    align-items: flex-end;
    overflow: hidden;
  }
  .pls.grid .art .title {
    width: 100%;
    padding: 0.5rem 0.6rem;
    background: linear-gradient(transparent, rgba(0, 0, 0, 0.75));
    color: #fff;
    font-weight: 600;
    font-size: 0.9rem;
    text-shadow: 0 1px 3px rgba(0, 0, 0, 0.6);
  }
  .pls.grid .actions {
    position: absolute;
    top: 6px;
    right: 6px;
  }
  .pls.grid .actions .link {
    background: rgba(0, 0, 0, 0.5);
    color: #fff;
    border-radius: 6px;
    padding: 0.15rem 0.4rem;
    line-height: 1;
  }
  .pl[draggable='true'] {
    cursor: grab;
  }
  .badge {
    font-size: 0.7rem;
    background: var(--accent);
    color: var(--accent-text);
    padding: 0.1rem 0.4rem;
    border-radius: 999px;
  }
  .like.on {
    color: var(--accent);
  }
  .like.on :global(svg) {
    fill: currentColor;
  }
  .fav-art {
    background: linear-gradient(135deg, var(--accent), color-mix(in srgb, var(--accent) 40%, #7b2ff7));
    position: relative;
    color: #fff;
  }
  .fav-art :global(svg) {
    position: absolute;
    top: 50%;
    left: 50%;
    transform: translate(-50%, -60%);
    fill: currentColor;
  }
  .fav-grip {
    cursor: default;
    color: var(--accent);
  }
  .fav-grip :global(svg) {
    fill: currentColor;
  }
</style>
