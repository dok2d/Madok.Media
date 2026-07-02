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
    await loadBackups();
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

  interface Backup {
    name: string;
    size_bytes: number;
    mod_time: string;
  }
  let backups: Backup[] = [];
  let backupsConfigured = true;
  let backupsLoaded = false;
  async function loadBackups() {
    try {
      const r = await api.get<{ data: Backup[]; configured: boolean }>('/admin/backups');
      backups = r.data ?? [];
      backupsConfigured = r.configured;
    } catch {
      backups = [];
    } finally {
      backupsLoaded = true;
    }
  }
  function fmtSize(n: number): string {
    if (n >= 1 << 30) return (n / (1 << 30)).toFixed(1) + ' ГБ';
    if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + ' МБ';
    if (n >= 1 << 10) return (n / (1 << 10)).toFixed(0) + ' КБ';
    return n + ' Б';
  }
  function fmtDate(iso: string): string {
    const d = new Date(iso);
    return isNaN(d.getTime()) ? iso : d.toLocaleString();
  }
  let backupInput: HTMLInputElement;
  let uploading = false;
  let uploadMsg = '';
  async function uploadBackup(e: Event) {
    const file = (e.target as HTMLInputElement).files?.[0];
    if (!file) return;
    if (!file.name.endsWith('.dump')) {
      uploadMsg = 'Ожидается файл pg_dump с расширением .dump';
      return;
    }
    uploading = true;
    uploadMsg = '';
    try {
      const fd = new FormData();
      fd.append('file', file);
      const res = await fetch('/api/v1/admin/backups', {
        method: 'POST',
        credentials: 'include',
        body: fd,
      });
      if (!res.ok) {
        const j = await res.json().catch(() => null);
        throw new Error(j?.error?.message ?? `HTTP ${res.status}`);
      }
      uploadMsg = 'Загружено. Восстановление выполняется вручную: pg_restore в контейнере db.';
      await loadBackups();
    } catch (err) {
      uploadMsg = 'Ошибка: ' + (err as Error).message;
    } finally {
      uploading = false;
      if (backupInput) backupInput.value = '';
    }
  }

  let cleaning = false;
  let cleanupMsg = '';
  // Runs through the shared maintenance queue (see Сканер → Процессы), so it
  // never races a scan and is cancellable per-job like everything else.
  async function cleanup() {
    if (!(await confirmModal('Слить дубликаты исполнителей/альбомов и удалить пустые (без треков)?', { ok: 'Очистить' }))) return;
    cleaning = true;
    cleanupMsg = '';
    try {
      await api.post('/admin/jobs', { kind: 'cleanup' });
      cleanupMsg = 'Поставлено в очередь — результат и прогресс в «Сканер → Процессы».';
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
  <a href="#/admin/duplicates">Дубликаты</a>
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
    >{cleaning ? 'Ставлю в очередь…' : 'Слить дубликаты и очистить пустые'}</button
  >
  {#if cleanupMsg}<p class="lbl">{cleanupMsg}</p>{/if}
</div>

<div class="card maint">
  <h2>Резервные копии базы</h2>
  {#if !backupsLoaded}
    <p class="lbl">Загрузка…</p>
  {:else if !backupsConfigured}
    <p class="lbl">Каталог бэкапов не смонтирован в контейнер приложения.</p>
  {:else if !backups.length}
    <p class="lbl">Бэкапов пока нет. Их создаёт фоновый сервис pg_dump по расписанию.</p>
  {:else}
    <p class="lbl">Создаются автоматически (pg_dump). Восстановление — <code>pg_restore</code> из скачанного файла.</p>
    <table class="backups">
      <thead>
        <tr><th>Файл</th><th class="r">Размер</th><th>Создан</th><th></th></tr>
      </thead>
      <tbody>
        {#each backups as b (b.name)}
          <tr>
            <td class="name">{b.name}</td>
            <td class="r muted">{fmtSize(b.size_bytes)}</td>
            <td class="muted">{fmtDate(b.mod_time)}</td>
            <td class="r">
              <button on:click={() => api.download(`/admin/backups/${encodeURIComponent(b.name)}/download`)}
                >Скачать</button
              >
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
  {#if backupsConfigured}
    <div class="uploadrow">
      <input
        type="file"
        accept=".dump"
        bind:this={backupInput}
        on:change={uploadBackup}
        style="display:none"
      />
      <button on:click={() => backupInput.click()} disabled={uploading}>
        {uploading ? 'Загрузка…' : 'Загрузить бэкап (.dump)'}
      </button>
      <span class="lbl">Файл ляжет рядом с автоматическими (префикс uploaded_), ротация его не тронет.</span>
    </div>
    {#if uploadMsg}<p class="lbl">{uploadMsg}</p>{/if}
  {/if}
</div>

<style>
  .uploadrow {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    flex-wrap: wrap;
    margin-top: var(--space-3);
  }
  .backups {
    width: 100%;
    border-collapse: collapse;
    margin-top: var(--space-2);
    font-size: var(--fs-sm);
  }
  .backups th,
  .backups td {
    padding: 0.4rem 0.5rem;
    border-bottom: 1px solid var(--border);
    text-align: left;
  }
  .backups thead th {
    color: var(--text-secondary);
    font-size: var(--fs-xs);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .backups .r {
    text-align: right;
    white-space: nowrap;
  }
  .backups .name {
    font-family: monospace;
    word-break: break-all;
  }
  .backups tbody tr:hover {
    background: var(--bg-secondary);
  }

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
