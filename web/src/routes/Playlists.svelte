<script lang="ts">
  import { onMount } from 'svelte';
  import { clickOutside } from '../lib/clickOutside';
  import { api } from '../api/client';

  interface Playlist {
    id: string;
    name: string;
    shared: boolean;
    is_smart: boolean;
    track_count: number;
    cover_path?: string;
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

  let openMenu: string | null = null;

  async function load() {
    try {
      playlists = (await api.get<{ data: Playlist[] }>('/playlists')).data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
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

<h1>Плейлисты</h1>
{#if error}<p class="err">{error}</p>{/if}

<form class="create" on:submit|preventDefault={create}>
  <input placeholder="Новый плейлист" bind:value={newName} />
  <button class="primary" type="submit" disabled={creating}>Создать</button>
  <a class="btn" href="#/playlists/new-smart">🪄 Smart</a>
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
  <ul class="list">
    {#each playlists as p (p.id)}
      <li>
        <a href={'#/playlists/' + p.id}
          >{#if p.is_smart}🪄
          {/if}{p.name}</a
        >
        <span class="muted">{p.track_count} трек(ов)</span>
        {#if p.shared}<span class="badge">общий</span>{/if}
        <span class="actions">
          <button class="link" on:click={() => (openMenu = openMenu === p.id ? null : p.id)}
            aria-label="Действия">⋯</button
          >
          {#if openMenu === p.id}
            <div class="menu card" use:clickOutside={() => (openMenu = null)}>
              {#if p.shared}<button on:click={() => copyToMe(p.id)}>Добавить себе</button>{/if}
              <button on:click={() => downloadPl(p.id)}>Скачать</button>
            </div>
          {/if}
        </span>
      </li>
    {/each}
  </ul>
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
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
  .menu {
    position: absolute;
    right: 0;
    top: 100%;
    z-index: 10;
    display: flex;
    flex-direction: column;
    min-width: 160px;
    padding: 0.25rem;
  }
  .menu button {
    text-align: left;
    background: none;
    border: none;
    padding: 0.4rem 0.5rem;
    color: var(--text-primary);
    cursor: pointer;
    border-radius: 4px;
  }
  .menu button:hover {
    background: var(--bg-secondary);
  }
  .create {
    display: flex;
    gap: 0.5rem;
    margin: 1rem 0;
  }
  .import {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    max-width: 480px;
    margin-bottom: 1rem;
  }
  .list {
    list-style: none;
    padding: 0;
  }
  .list li {
    display: flex;
    gap: 0.75rem;
    align-items: center;
    padding: 0.5rem 0;
    border-bottom: 1px solid var(--border);
  }
  .badge {
    font-size: 0.7rem;
    background: var(--accent);
    color: var(--accent-text);
    padding: 0.1rem 0.4rem;
    border-radius: 999px;
  }
</style>
