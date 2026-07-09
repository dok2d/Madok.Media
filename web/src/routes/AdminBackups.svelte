<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { api } from '../api/client';
  import Crumbs from '../lib/Crumbs.svelte';
  import Icon from '../lib/Icon.svelte';

  interface Backup {
    name: string;
    size_bytes: number;
    mod_time: string;
  }
  interface Disk {
    label: string;
    path: string;
    total_bytes: number;
    free_bytes: number;
  }
  let backups: Backup[] = [];
  let disks: Disk[] = [];
  let configured = true;
  let creating = false;
  let lastError = '';
  let loaded = false;
  let error = '';

  async function load() {
    try {
      const r = await api.get<{
        data: Backup[];
        configured: boolean;
        creating: boolean;
        last_error: string;
        disks: Disk[];
      }>('/admin/backups');
      backups = r.data ?? [];
      configured = r.configured;
      creating = r.creating ?? false;
      lastError = r.last_error ?? '';
      disks = r.disks ?? [];
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loaded = true;
    }
  }

  // «Создать бэкап»: the dump runs server-side in the background; poll the
  // list until `creating` drops and the new file shows up.
  let poll: ReturnType<typeof setInterval> | null = null;
  async function createNow() {
    error = '';
    try {
      await api.post('/admin/backups/create', {});
      creating = true;
      if (!poll)
        poll = setInterval(async () => {
          await load();
          if (!creating && poll) {
            clearInterval(poll);
            poll = null;
          }
        }, 3000);
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onDestroy(() => {
    if (poll) clearInterval(poll);
  });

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
  function usedFrac(d: Disk): number {
    return d.total_bytes ? (d.total_bytes - d.free_bytes) / d.total_bytes : 0;
  }

  let backupInput: HTMLInputElement;
  let uploading = false;
  let uploadMsg = '';
  async function uploadBackup(e: Event) {
    const file = (e.target as HTMLInputElement).files?.[0];
    if (!file) return;
    if (!file.name.endsWith('.dump') && !file.name.endsWith('.tar.gz')) {
      uploadMsg = 'Ожидается .dump (только БД) или .tar.gz (БД + обложки)';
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
      uploadMsg = 'Загружено.';
      await load();
    } catch (err) {
      uploadMsg = 'Ошибка: ' + (err as Error).message;
    } finally {
      uploading = false;
      if (backupInput) backupInput.value = '';
    }
  }

  onMount(load);
</script>

<Crumbs items={[{ title: 'Админка', href: '#/admin' }]} current="Бэкапы" />
<div class="head">
  <h1>Бэкапы {#if backups.length}<span class="count">{backups.length}</span>{/if}</h1>
  <div class="tools">
    <input type="file" accept=".dump,.tar.gz,.gz" bind:this={backupInput} on:change={uploadBackup} style="display:none" />
    <button on:click={() => backupInput.click()} disabled={uploading || !configured}>
      {uploading ? 'Загрузка…' : 'Загрузить .dump / .tar.gz'}
    </button>
    <button class="primary" on:click={createNow} disabled={creating || !configured}>
      <Icon name="download" size={14} />
      {creating ? 'Создаётся…' : 'Создать бэкап (БД + обложки)'}
    </button>
  </div>
</div>
{#if error}<p class="err">{error}</p>{/if}
{#if lastError}<p class="err">Последний ручной бэкап не удался: {lastError}</p>{/if}
{#if uploadMsg}<p class="muted">{uploadMsg}</p>{/if}

{#if disks.length}
  <div class="disks">
    {#each disks as d (d.label)}
      <div class="disk card">
        <div class="dtop">
          <span class="dlabel">{d.label}</span>
          <span class="muted dfree">свободно {fmtSize(d.free_bytes)} из {fmtSize(d.total_bytes)}</span>
        </div>
        <div class="bar">
          <div
            class="fill"
            class:warn={usedFrac(d) > 0.8}
            class:crit={usedFrac(d) > 0.93}
            style={`width:${Math.round(usedFrac(d) * 100)}%`}
          ></div>
        </div>
        <div class="dpath muted">{d.path}</div>
      </div>
    {/each}
  </div>
{/if}

{#if !loaded}
  <p class="muted">Загрузка…</p>
{:else if !configured}
  <p class="muted">Каталог бэкапов не смонтирован в контейнер приложения.</p>
{:else if !backups.length}
  <p class="muted">Бэкапов пока нет. Их создаёт фоновый сервис pg_dump по расписанию — или кнопка выше.</p>
{:else}
  <table class="backups">
    <thead>
      <tr><th>Файл</th><th class="r">Размер</th><th>Создан</th><th></th></tr>
    </thead>
    <tbody>
      {#each backups as b (b.name)}
        <tr>
          <td class="name">{b.name}{#if b.name.endsWith('.tar.gz')}<span class="kind">БД + обложки</span>{/if}</td>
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

<details class="restore card">
  <summary>Как восстановиться из бэкапа</summary>
  <ol>
    <li>
      Остановите приложение (база и прокси продолжают работать):
      <code>podman stop madok-media_app_1</code>
    </li>
    <li>
      Если бэкап — архив <code>.tar.gz</code> (БД + обложки), сначала распакуйте его:
      <code>tar -xzf &lt;файл&gt;.tar.gz</code> — внутри <code>database.dump</code> и папка <code>covers/</code>.
      Для простого <code>.dump</code> этот шаг не нужен.
    </li>
    <li>
      Восстановите базу из дампа (файлы лежат на томе <code>pg_backups</code>,
      внутри контейнера базы он же виден бэкап-сервису как <code>/backups</code>):
      <code>podman exec -i madok-media_backup_1 pg_restore --clean --if-exists -d "$PGDATABASE" -h db -U "$PGUSER" /backups/database.dump</code>
      (для простого бэкапа — <code>/backups/&lt;файл&gt;.dump</code>).
    </li>
    <li>
      Обложки: из архива <code>.tar.gz</code> разложите папку <code>covers/</code> обратно в кэш обложек
      (<code>cp -au covers/. /covers/</code>, том смонтировать rw). Кроме архива их также
      зеркалирует бэкап-сервис в <code>/backups/covers</code>. Что не восстановили руками — со временем
      добьётся система: обложки альбомов вытащит рескан, портреты/постеры — фоновые фетчеры,
      спрайты пересчитаются при просмотре. Кастомные обложки (загруженные, выбранные кадры)
      восстанавливаются ТОЛЬКО из бэкапа — рескан их не вернёт.
    </li>
    <li>Запустите приложение снова: <code>podman start madok-media_app_1</code></li>
  </ol>
  <p class="muted">
    Восстановление всегда ручное и осознанное — сервер никогда не выполняет pg_restore сам.
    Загруженные через форму дампы получают префикс <code>uploaded_</code> и не ротируются.
  </p>
</details>

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
  }
  .head h1 {
    margin: 0;
  }
  .count {
    font-size: var(--fs-sm);
    font-weight: 400;
    color: var(--text-secondary);
    margin-left: 0.35rem;
  }
  .tools {
    display: flex;
    gap: var(--space-2);
    flex-wrap: wrap;
  }
  .tools .primary {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
  .err {
    color: var(--danger);
  }
  .disks {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(230px, 1fr));
    gap: var(--space-3);
    margin-bottom: var(--space-4);
  }
  .disk {
    background: var(--bg-elevated);
    box-shadow: var(--shadow-1);
  }
  .dtop {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    gap: var(--space-2);
    margin-bottom: var(--space-2);
  }
  .dlabel {
    font-weight: var(--weight-semibold);
  }
  .dfree {
    font-size: var(--fs-xs);
    white-space: nowrap;
  }
  .bar {
    height: 8px;
    border-radius: var(--radius-pill);
    background: var(--bg-secondary);
    overflow: hidden;
  }
  .fill {
    height: 100%;
    border-radius: var(--radius-pill);
    background: var(--accent);
    transition: width 0.3s ease;
  }
  .fill.warn {
    background: var(--warning);
  }
  .fill.crit {
    background: var(--danger);
  }
  .dpath {
    margin-top: var(--space-1);
    font-size: var(--fs-xs);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .backups {
    width: 100%;
    border-collapse: collapse;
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
  .restore {
    margin-top: var(--space-5);
    background: var(--bg-elevated);
    box-shadow: var(--shadow-1);
  }
  .restore summary {
    cursor: pointer;
    font-weight: var(--weight-semibold);
  }
  .restore ol {
    margin: var(--space-3) 0 var(--space-2);
    padding-left: 1.4rem;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    font-size: var(--fs-sm);
  }
  .restore code {
    display: inline-block;
    background: var(--bg-secondary);
    border-radius: var(--radius-xs);
    padding: 0.1rem 0.4rem;
    font-size: var(--fs-xs);
    word-break: break-all;
    margin-top: 0.2rem;
  }
  .restore p {
    font-size: var(--fs-xs);
    margin: 0;
  }
  .kind {
    margin-left: 0.5rem;
    font-size: 0.72rem;
    padding: 0.05rem 0.4rem;
    border-radius: var(--radius-pill);
    background: var(--bg-secondary);
    color: var(--text-secondary);
  }
</style>
