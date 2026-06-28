<script lang="ts">
  import { onMount } from 'svelte';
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
</script>

<h1>Админ-панель</h1>
<nav class="tabs">
  <a href="#/admin/users">Пользователи</a>
  <a href="#/admin/invites">Инвайты</a>
  <a href="#/admin/scanner">Сканер</a>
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
</style>
