<script lang="ts">
  import { onMount } from 'svelte';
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
    await loadBackups();
  });

  // Grouped stats table; `warn` rows highlight non-zero values (they mean
  // "needs attention"), `href` links straight to where the number is handled.
  interface StatRow {
    key: keyof Dash;
    label: string;
    hint?: string;
    href?: string;
    warn?: boolean;
  }
  const statGroups: { title: string; rows: StatRow[] }[] = [
    {
      title: 'Пользователи',
      rows: [
        { key: 'users', label: 'Всего', href: '#/admin/users' },
        { key: 'active_users_week', label: 'Активных за неделю', hint: 'Слушали или смотрели что-то за последние 7 дней' },
      ],
    },
    {
      title: 'Каталог',
      rows: [
        { key: 'tracks', label: 'Треков' },
        { key: 'videos', label: 'Видео' },
        { key: 'video_groups', label: 'Видео-групп', hint: 'Сериалы, подкасты и прочие контейнеры' },
      ],
    },
    {
      title: 'Требует внимания',
      rows: [
        { key: 'failed_files', label: 'Файлы с ошибками', hint: 'Не удалось обработать при сканировании', href: '#/admin/scanner', warn: true },
        { key: 'unidentified', label: 'Не опознано', hint: 'Треки без исполнителя/альбома или с заглушками «(Unknown …)»', href: '#/admin/unidentified', warn: true },
        { key: 'pending_scrobbles', label: 'Скробблы в очереди', hint: 'Ждут отправки в Last.fm', warn: true },
      ],
    },
  ];
  const fmtNum = (n: number) => n.toLocaleString('ru-RU');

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

</script>

<h1>Админ-панель</h1>
<nav class="tabs">
  <a href="#/admin/users">Пользователи</a>
  <a href="#/admin/invites">Инвайты</a>
  <a href="#/admin/scanner">Обслуживание</a>
  <a href="#/admin/sections">Разделы</a>
  <a href="#/admin/unidentified">Не опознано</a>
  <a href="#/admin/duplicates">Дубликаты</a>
</nav>

{#if error}<p class="err">{error}</p>{/if}
{#if d}
  <div class="card statcard">
    <table class="stats">
      <tbody>
        {#each statGroups as g (g.title)}
          <tr class="ghead"><th colspan="2">{g.title}</th></tr>
          {#each g.rows as row (row.key)}
            <tr>
              <td class="lblcell">
                {#if row.href}<a href={row.href}>{row.label}</a>{:else}{row.label}{/if}
                {#if row.hint}<span class="hintline muted">{row.hint}</span>{/if}
              </td>
              <td class="val" class:warnval={row.warn && d[row.key] > 0} class:okval={row.warn && d[row.key] === 0}>
                {fmtNum(d[row.key])}
              </td>
            </tr>
          {/each}
        {/each}
      </tbody>
    </table>
  </div>
{/if}

<p class="hint muted">
  Обслуживание базы — сканирование, актуализация меты, BPM, портреты, очистка каталога и вычистка
  дубликатов — собрано в разделе <a href="#/admin/scanner">Обслуживание</a> (панель «Процессы»).
</p>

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
  .statcard {
    max-width: 560px;
    padding: var(--space-2) var(--space-3);
  }
  .stats {
    width: 100%;
    border-collapse: collapse;
  }
  .stats .ghead th {
    text-align: left;
    color: var(--text-secondary);
    font-size: var(--fs-xs);
    font-weight: var(--weight-semibold);
    text-transform: uppercase;
    letter-spacing: 0.05em;
    padding: var(--space-3) 0 var(--space-1);
  }
  .stats tr:first-child.ghead th {
    padding-top: var(--space-1);
  }
  .stats td {
    padding: 0.35rem 0;
    border-top: 1px solid var(--border);
    vertical-align: middle;
  }
  .lblcell a {
    color: var(--text-primary);
    text-decoration: underline;
    text-decoration-color: var(--border);
    text-underline-offset: 3px;
  }
  .lblcell a:hover {
    color: var(--accent);
    text-decoration-color: var(--accent);
  }
  .hintline {
    display: block;
    font-size: var(--fs-xs);
  }
  .val {
    text-align: right;
    font-size: var(--fs-md);
    font-weight: var(--weight-semibold);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    padding-left: var(--space-3);
  }
  .val.warnval {
    color: var(--warning);
  }
  .val.okval {
    color: var(--success);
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
