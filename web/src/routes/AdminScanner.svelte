<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { api } from '../api/client';
  import { confirmModal, alertModal } from '../lib/modal';
  import type { Section } from '../api/types';
  import TreeNode from '../lib/TreeNode.svelte';
  import MetaEditor from '../lib/MetaEditor.svelte';

  let editingPath = ''; // when set, the meta editor modal is open for this folder

  interface Status {
    is_running: boolean;
    current_root: string;
    progress_percent: number;
    failed_count: number;
    last_full_scan_at: string;
    last_incremental_scan_at: string;
  }
  interface Failed {
    id: string;
    path: string;
    media_type: string;
    error: string;
    attempts: number;
  }

  let status: Status | null = null;
  let failed: Failed[] = [];
  let error = '';
  let timer: ReturnType<typeof setInterval>;

  // Directory picker (limited to media roots by the server).
  let roots: { name: string; path: string }[] = [];
  let selectedPath = '';
  let selectedCount = 0; // catalog rows under the selected folder

  // Directory → section assignment.
  let sections: Section[] = [];
  let dirSectionId = '';
  async function loadSections() {
    try {
      const [v, m] = await Promise.all([
        api.get<{ data: Section[] }>('/sections', { domain: 'video' }),
        api.get<{ data: Section[] }>('/sections', { domain: 'music' }),
      ]);
      sections = [...(v.data ?? []), ...(m.data ?? [])];
    } catch {
      sections = [];
    }
  }
  // Apply the chosen section to the selected directory. For most sections this
  // just re-tags the already-scanned movies/tracks in place (no rescan). Moving
  // into the Series section is a cross-table change (movies → episodes), which a
  // re-tag can't do — so we purge the folder's rows and rescan, letting the
  // scanner reclassify the files as a series.
  let assignBusy = false;
  async function assignSection() {
    if (!selectedPath || assignBusy) return;
    const dest = sections.find((s) => s.id === dirSectionId);
    const needsRescan = dest?.content_type === 'series';

    if (needsRescan) {
      const ok = await confirmModal(
        `Папка будет отнесена к разделу «${dest?.name}». Записи по этой папке (${selectedCount}) будут пересозданы сканированием как сериал — это единственный способ превратить фильмы в эпизоды. Продолжить?`,
        { ok: 'Переместить и сканировать' },
      );
      if (!ok) return;
    }

    assignBusy = true;
    try {
      await api.put('/admin/section-dir', { path: selectedPath, section_id: dirSectionId });
      if (needsRescan) {
        await api.post(
          '/admin/scan/purge?' + new URLSearchParams({ path: selectedPath, hard: 'true' }).toString(),
        );
        await api.post('/admin/scan/start?' + new URLSearchParams({ path: selectedPath }).toString());
        await loadStatus();
        await loadSections();
        await alertModal(
          `Запущено пересканирование папки как «${dest?.name}». Следите за прогрессом в статусе сканера ниже — эпизоды появятся в Сериалах по завершении.`,
        );
      } else {
        await loadSections();
        await alertModal(
          dirSectionId
            ? `Готово: папка отнесена к разделу «${dest?.name ?? ''}». Перетегировано записей в базе: ${selectedCount} (без пересканирования).`
            : 'Готово: раздел снят с папки.',
        );
      }
    } catch (e) {
      error = (e as Error).message;
      await alertModal('Не удалось переместить: ' + (e as Error).message);
    } finally {
      assignBusy = false;
    }
  }

  async function pick(p: string) {
    selectedPath = selectedPath === p ? '' : p; // toggle off if re-clicked
    selectedCount = 0;
    dirSectionId = '';
    if (selectedPath) {
      try {
        selectedCount = (
          await api.get<{ count: number }>('/admin/scan/count', { path: selectedPath })
        ).count;
      } catch {
        selectedCount = 0;
      }
      try {
        dirSectionId =
          (await api.get<{ section_id: string | null }>('/admin/section-dir', { path: selectedPath }))
            .section_id ?? '';
      } catch {
        dirSectionId = '';
      }
    }
  }
  async function purge() {
    if (!selectedPath) return;
    if (
      !(await confirmModal(
        `Вычистить из базы ${selectedCount} записей по папке\n${selectedPath}\n(включая вложенные)? Файлы на диске не удаляются.`,
        { ok: 'Вычистить', danger: true },
      ))
    )
      return;
    const n = (
      await api.post<{ removed: number }>(
        '/admin/scan/purge?' + new URLSearchParams({ path: selectedPath, hard: 'true' }).toString(),
      )
    ).removed;
    await alertModal(`Удалено записей: ${n}`);
    selectedCount = 0;
    await loadStatus();
  }

  async function loadStatus() {
    try {
      status = await api.get<Status>('/admin/scan/status');
    } catch (e) {
      error = (e as Error).message;
    }
  }
  async function loadFailed() {
    failed = (await api.get<{ data: Failed[] }>('/admin/failed-files')).data ?? [];
  }
  async function loadRoots() {
    roots = (await api.get<{ dirs: { name: string; path: string }[] }>('/admin/scan/browse')).dirs ?? [];
  }
  async function start(type: 'audio' | 'video' | 'all') {
    const q: Record<string, string> = {};
    if (type !== 'all') q.type = type;
    if (selectedPath) q.path = selectedPath;
    await api.post('/admin/scan/start?' + new URLSearchParams(q).toString());
    await loadStatus();
  }
  async function stop() {
    await api.post('/admin/scan/stop');
    await loadStatus();
  }
  async function retry(id: string) {
    await api.post(`/admin/failed-files/${id}/retry`);
    await loadFailed();
  }
  async function ignore(id: string) {
    await api.post(`/admin/failed-files/${id}/ignore`);
    await loadFailed();
  }

  // Artist "do not split" exceptions (multi-artist parsing).
  let noSplit: string[] = [];
  let nsName = '';
  async function loadNoSplit() {
    noSplit = (await api.get<{ data: string[] }>('/admin/artist-no-split')).data ?? [];
  }
  async function addNoSplit() {
    if (!nsName.trim()) return;
    await api.post('/admin/artist-no-split', { name: nsName.trim() });
    nsName = '';
    await loadNoSplit();
  }
  async function delNoSplit(name: string) {
    await api.del('/admin/artist-no-split?name=' + encodeURIComponent(name));
    await loadNoSplit();
  }

  onMount(() => {
    loadStatus();
    loadFailed();
    loadRoots();
    loadNoSplit();
    loadSections();
    timer = setInterval(loadStatus, 2000);
  });
  onDestroy(() => clearInterval(timer));
</script>

<h1>Сканер</h1>
<p><a href="#/admin">← Дашборд</a></p>
{#if error}<p class="err">{error}</p>{/if}

{#if status}
  <div class="card">
    <p>
      Статус: {status.is_running
        ? `выполняется (${status.current_root}, ${status.progress_percent.toFixed(0)}%)`
        : 'простаивает'}
    </p>
    <p class="muted">Ошибок: {status.failed_count}</p>

    <div class="picker">
      <p class="muted">
        Папка: {selectedPath || 'вся медиатека'}
        {#if selectedPath}
          <button class="link" on:click={() => pick(selectedPath)}>сбросить</button>
          <button class="link" on:click={() => start('all')} disabled={status.is_running}
            >сканировать папку</button
          >
          {#if selectedCount > 0}
            · в базе: {selectedCount}
            <button class="link" on:click={() => (editingPath = selectedPath)}>редактировать мету</button>
            <button class="link danger" on:click={purge}>вычистить базу по папке</button>
          {/if}
        {/if}
      </p>
      {#if selectedPath}
        <p class="muted secassign">
          Раздел этой папки:
          <select bind:value={dirSectionId}>
            <option value="">— не назначен —</option>
            {#each sections as sec (sec.id)}
              <option value={sec.id}>{sec.domain === 'music' ? '♪' : '🎬'} {sec.name}</option>
            {/each}
          </select>
          <button class="link" on:click={assignSection} disabled={assignBusy}
            >{assignBusy ? 'Перемещение…' : 'Переместить'}</button
          >
        </p>
      {/if}
      <div class="tree">
        {#each roots as r (r.path)}
          <TreeNode name={r.name} path={r.path} {selectedPath} onSelect={pick} />
        {/each}
      </div>
    </div>

    <div class="bar">
      <button class="primary" on:click={() => start('audio')} disabled={status.is_running}
        >Сканировать аудио</button
      >
      <button class="primary" on:click={() => start('video')} disabled={status.is_running}
        >Сканировать видео</button
      >
      <button on:click={() => start('all')} disabled={status.is_running}>Всё</button>
      <button on:click={stop} disabled={!status.is_running}>Остановить</button>
    </div>
  </div>
{/if}

<h2>Исполнители: список-исключений</h2>
<p class="muted">
  Имена из этого списка не разбиваются на нескольких исполнителей при сканировании (например «Earth,
  Wind &amp; Fire», «AC/DC»). Изменения применяются при следующем сканировании.
</p>
<div class="card">
  <div class="nsadd">
    <input
      placeholder="Имя, которое нельзя разбивать"
      bind:value={nsName}
      on:keydown={(e) => e.key === 'Enter' && addNoSplit()}
    />
    <button class="primary" on:click={addNoSplit}>Добавить</button>
  </div>
  {#if noSplit.length}
    <ul class="nslist">
      {#each noSplit as n (n)}
        <li>
          <span>{n}</span>
          <button class="link danger" on:click={() => delNoSplit(n)}>удалить</button>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="muted">Список пуст.</p>
  {/if}
</div>

<h2>Failed-файлы ({failed.length})</h2>
<table>
  <tbody>
    {#each failed as f (f.id)}
      <tr>
        <td>{f.path}</td>
        <td class="muted">{f.error}</td>
        <td>{f.attempts}</td>
        <td>
          <button on:click={() => retry(f.id)}>Повторить</button>
          <button on:click={() => ignore(f.id)}>Игнор</button>
        </td>
      </tr>
    {/each}
  </tbody>
</table>

{#if editingPath}
  <MetaEditor path={editingPath} on:close={() => (editingPath = '')} />
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .bar {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
  }
  .picker {
    margin: 0.5rem 0;
  }
  .tree {
    height: 55vh;
    min-height: 240px;
    max-height: 85vh;
    overflow: auto;
    border: 1px solid var(--border);
    border-radius: 6px;
    padding: 0.5rem;
    resize: vertical;
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
  }
  .link.danger {
    color: var(--danger);
  }
  .nsadd {
    display: flex;
    gap: 0.5rem;
    margin-bottom: 0.5rem;
  }
  .nsadd input {
    flex: 1;
  }
  .nslist {
    list-style: none;
    padding: 0;
    margin: 0;
  }
  .nslist li {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 0.3rem 0;
    border-bottom: 1px solid var(--border);
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  td {
    padding: 0.4rem 0.5rem;
    border-bottom: 1px solid var(--border);
  }
</style>
