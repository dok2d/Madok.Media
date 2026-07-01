<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { confirmModal } from '../lib/modal';
  import { api } from '../api/client';

  interface Dash {
    users: number;
    active_users_week: number;
    tracks: number;
    videos: number;
    video_groups: number;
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
    await loadBpm();
  });

  const cards: [keyof Dash, string][] = [
    ['users', 'Пользователей'],
    ['active_users_week', 'Активных за неделю'],
    ['tracks', 'Треков'],
    ['videos', 'Видео'],
    ['video_groups', 'Видео-групп'],
    ['failed_files', 'Failed-файлов'],
    ['unidentified', 'Не опознано'],
    ['pending_scrobbles', 'Pending скроблов'],
  ];

  // ── BPM recalculation (fills tracks with NULL bpm, with progress) ──
  interface BpmStatus {
    running: boolean;
    done: number;
    total: number;
    available: boolean;
    pending: number;
  }
  let bpm: BpmStatus | null = null;
  let bpmPoll: ReturnType<typeof setInterval> | null = null;
  async function loadBpm() {
    try {
      bpm = await api.get<BpmStatus>('/admin/bpm/status');
      if (bpm.running && !bpmPoll) {
        bpmPoll = setInterval(loadBpm, 1500);
      } else if (!bpm.running && bpmPoll) {
        clearInterval(bpmPoll);
        bpmPoll = null;
      }
    } catch {
      bpm = null;
    }
  }
  async function recalcBpm() {
    try {
      await api.post('/admin/bpm/analyze');
      await loadBpm();
    } catch (e) {
      cleanupMsg = 'BPM: ' + (e as Error).message;
    }
  }
  onDestroy(() => bpmPoll && clearInterval(bpmPoll));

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

{#if bpm}
  <div class="card maint">
    <h2>BPM</h2>
    {#if !bpm.available}
      <p class="lbl">Анализатор недоступен (нет aubio/ffmpeg в окружении).</p>
    {:else if bpm.running}
      <p class="lbl">Идёт анализ: {bpm.done} / {bpm.total}…</p>
      <progress value={bpm.done} max={bpm.total || 1}></progress>
    {:else}
      <p class="lbl">
        {bpm.pending > 0 ? `Треков без BPM: ${bpm.pending}` : 'У всех треков есть BPM.'}
      </p>
      <button class="primary" on:click={recalcBpm} disabled={bpm.pending === 0}>Пересчитать BPM</button>
    {/if}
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
  .tabs {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin: var(--space-2) 0 var(--space-5);
  }
  .tabs a {
    display: inline-block;
    padding: var(--space-1) var(--space-3);
    border: 1px solid var(--border);
    border-radius: var(--radius-pill);
    font-size: var(--fs-sm);
    text-decoration: none;
    background: var(--bg-secondary);
  }
  .tabs a:hover {
    border-color: var(--accent);
    color: var(--accent);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: var(--space-3);
  }
  .stat {
    text-align: center;
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    justify-content: center;
  }
  .num {
    font-size: var(--fs-xl);
    font-weight: var(--weight-semibold);
    line-height: 1.2;
  }
  .lbl {
    color: var(--text-secondary);
    font-size: var(--fs-sm);
  }
  .maint {
    margin-top: var(--space-5);
    max-width: 560px;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    align-items: flex-start;
  }
  .maint h2 {
    margin: 0;
  }
</style>
