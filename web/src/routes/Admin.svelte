<script lang="ts">
  import { onMount } from 'svelte';
  import { confirmModal } from '../lib/modal';
  import { api } from '../api/client';

  interface Dash {
    users: number;
    active_users_week: number;
    tracks: number;
    movies: number;
    series: number;
    episodes: number;
    failed_files: number;
    pending_scrobbles: number;
    unidentified: number;
  }
  let d: Dash | null = null;
  let error = '';
  onMount(async () => {
    try {
      d = await api.get<Dash>('/admin/dashboard');
    } catch (e) {
      error = (e as Error).message;
    }
  });

  const cards: [keyof Dash, string][] = [
    ['users', 'Пользователей'],
    ['active_users_week', 'Активных за неделю'],
    ['tracks', 'Треков'],
    ['movies', 'Фильмов'],
    ['series', 'Сериалов'],
    ['episodes', 'Эпизодов'],
    ['failed_files', 'Failed-файлов'],
    ['unidentified', 'Не опознано'],
    ['pending_scrobbles', 'Pending скроблов'],
  ];

  let cleaning = false;
  let cleanupMsg = '';
  async function cleanup() {
    if (!(await confirmModal('Слить дубликаты исполнителей/альбомов и удалить пустые (без треков)?', { ok: 'Очистить' }))) return;
    cleaning = true;
    cleanupMsg = '';
    try {
      const r = await api.post<{
        merged_artists: number;
        merged_albums: number;
        merged_genres: number;
        deleted_albums: number;
        deleted_artists: number;
        deleted_genres: number;
      }>('/admin/cleanup');
      cleanupMsg = `Слито — исполнителей: ${r.merged_artists}, альбомов: ${r.merged_albums}, жанров: ${r.merged_genres}. Удалено пустых — альбомов: ${r.deleted_albums}, исполнителей: ${r.deleted_artists}, жанров: ${r.deleted_genres}.`;
    } catch (e) {
      cleanupMsg = 'Ошибка: ' + (e as Error).message;
    } finally {
      cleaning = false;
    }
  }
</script>

<h1>Админ-панель</h1>
<nav class="tabs">
  <a href="#/admin/users">Пользователи</a>
  <a href="#/admin/invites">Инвайты</a>
  <a href="#/admin/scanner">Сканер</a>
  <a href="#/admin/sections">Разделы</a>
  <a href="#/admin/unidentified">Не опознано</a>
</nav>

{#if error}<p class="err">{error}</p>{/if}
{#if d}
  <div class="grid">
    {#each cards as [key, label]}
      <div class="card stat">
        <div class="num">{d[key]}</div>
        <div class="lbl">{label}</div>
      </div>
    {/each}
  </div>
{/if}

<div class="card maint">
  <h2>Очистка каталога</h2>
  <p class="lbl">
    Сливает дубликаты исполнителей и альбомов (одинаковые названия) и удаляет записи без треков.
  </p>
  <button class="primary" on:click={cleanup} disabled={cleaning}
    >{cleaning ? 'Очистка…' : 'Слить дубликаты и очистить пустые'}</button
  >
  {#if cleanupMsg}<p class="lbl">{cleanupMsg}</p>{/if}
</div>

<style>
  .err {
    color: var(--danger);
  }
  .tabs {
    display: flex;
    gap: 1rem;
    margin: 0.5rem 0 1.5rem;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
    gap: 1rem;
  }
  .stat {
    text-align: center;
  }
  .num {
    font-size: 2rem;
    font-weight: 700;
  }
  .lbl {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
  .maint {
    margin-top: 1.5rem;
    max-width: 560px;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    align-items: flex-start;
  }
</style>
