<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { api } from '../api/client';
  import { confirmModal, alertModal } from '../lib/modal';
  import Crumbs from '../lib/Crumbs.svelte';
  import type { Section } from '../api/types';
  import TreeNode from '../lib/TreeNode.svelte';
  import MetaEditor from '../lib/MetaEditor.svelte';
  import Icon from '../lib/Icon.svelte';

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
  // Apply the chosen section to the selected directory. The backend re-parses
  // the rows under this folder IN PLACE (no rescan, no ffprobe): a video move
  // recomputes containers/ordinals, audio is retagged. Progress shows on the
  // scan status below.
  let assignBusy = false;
  async function assignSection() {
    if (!selectedPath || assignBusy) return;
    const dest = sections.find((s) => s.id === dirSectionId);
    assignBusy = true;
    try {
      const res = await api.put<{ status: string; message?: string }>('/admin/section-dir', {
        path: selectedPath,
        section_id: dirSectionId,
      });
      await loadStatus();
      await loadSections();
      await loadDirInfo();
      if (res?.status === 'deferred') {
        await alertModal(res.message ?? 'Назначение сохранено, применится позже.');
      } else {
        await alertModal(
          dirSectionId
            ? `Папка отнесена к разделу «${dest?.name ?? ''}». Идёт перенос на месте (без пересканирования) — прогресс в статусе сканера ниже.`
            : 'Раздел снят с папки. Идёт пересчёт.',
        );
      }
    } catch (e) {
      error = (e as Error).message;
      await alertModal('Не удалось переместить: ' + (e as Error).message);
    } finally {
      assignBusy = false;
    }
  }

  interface DirInfo {
    audio_files: number;
    audio_indexed: number;
    video_files: number;
    video_indexed: number;
    section_id: string | null;
  }
  let dirInfo: DirInfo | null = null;

  async function pick(p: string) {
    selectedPath = selectedPath === p ? '' : p; // toggle off if re-clicked
    selectedCount = 0;
    dirSectionId = '';
    dirInfo = null;
    if (selectedPath) await loadDirInfo();
  }
  async function loadDirInfo() {
    if (!selectedPath) return;
    try {
      dirInfo = await api.get<DirInfo>('/admin/scan/dirinfo', { path: selectedPath });
      dirSectionId = dirInfo.section_id ?? '';
      selectedCount = dirInfo.audio_indexed + dirInfo.video_indexed;
    } catch {
      dirInfo = null;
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
    await loadDirInfo();
  }

  let wasRunning = false;
  async function loadStatus() {
    try {
      status = await api.get<Status>('/admin/scan/status');
      // When a scan/reassign finishes, refresh the (now stale) directory counts.
      if (wasRunning && !status.is_running) {
        if (selectedPath) await loadDirInfo();
        await loadFailed();
      }
      wasRunning = status.is_running;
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
  // Full metadata refresh: a non-incremental pass over ALL media roots. Every
  // file is re-probed (ffprobe) and its DB row is UPDATEd in place — ids,
  // history, favorites and playlists are preserved; nothing is recreated.
  async function refreshMeta() {
    if (
      !(await confirmModal(
        'Перечитать теги всех файлов и обновить данные в базе на месте?\n' +
          'ID треков, история, избранное и плейлисты сохраняются. Может занять время на большой библиотеке.',
        { ok: 'Актуализировать' },
      ))
    )
      return;
    try {
      await api.post('/admin/scan/start');
    } catch (e) {
      error = (e as Error).message;
      await alertModal('Не удалось запустить: ' + (e as Error).message);
    }
    await loadStatus();
  }

  // Artist portraits: fetch pass over artists without an image (Deezer → cache).
  let artistImg = { pending: 0, done: 0, running: false };
  async function loadArtistImgStatus() {
    try {
      const r = await api.get<{ pending: number; done: number }>('/admin/artist-images/status');
      artistImg = { ...artistImg, pending: r.pending ?? 0, done: r.done ?? 0 };
    } catch {
      /* optional */
    }
  }
  async function runArtistImages() {
    artistImg.running = true;
    try {
      await api.post('/admin/artist-images/run');
      await alertModal('Загрузка изображений запущена в фоне. Батч до 400 исполнителей за проход; статус обновится по мере загрузки.');
    } catch (e) {
      await alertModal('Не удалось запустить: ' + (e as Error).message);
    } finally {
      artistImg.running = false;
      await loadArtistImgStatus();
    }
  }

  async function start(type: 'audio' | 'video' | 'all') {
    const q: Record<string, string> = {};
    if (type !== 'all') q.type = type;
    if (selectedPath) q.path = selectedPath;
    try {
      await api.post('/admin/scan/start?' + new URLSearchParams(q).toString());
    } catch (e) {
      error = (e as Error).message; // e.g. 409 when a scan is already running
      await alertModal('Не удалось запустить сканирование: ' + (e as Error).message);
    }
    await loadStatus();
  }

  // "Scan into section": a folder is indexed only when it belongs to a section,
  // so ensure the assignment exists (assign the picked one if needed) before the
  // scan — otherwise every file is skipped and nothing appears.
  async function scanIntoSection() {
    if (!selectedPath) return;
    if (!dirSectionId) {
      await alertModal('Сначала выберите раздел для этой папки в списке «Раздел этой папки».');
      return;
    }
    try {
      if (dirInfo?.section_id !== dirSectionId) {
        await api.put('/admin/section-dir', { path: selectedPath, section_id: dirSectionId });
        await loadDirInfo();
      }
    } catch (e) {
      error = (e as Error).message;
      await alertModal('Не удалось назначить раздел: ' + (e as Error).message);
      return;
    }
    await start('all');
  }

  // "Scan into catalog": index the folder's audio into the main music catalog
  // (artists/albums/genres/all tracks). Tracks keep section_id NULL unless the
  // folder is assigned to a music section, so this is the path for ordinary
  // music that shouldn't live in a custom section.
  async function scanIntoCatalog() {
    if (!selectedPath) return;
    if (dirInfo?.section_id) {
      const ok = await confirmModal(
        'Эта папка привязана к разделу — аудио попадёт в него, а не в каталог. Чтобы класть в каталог, сначала снимите раздел («— не назначен —» → Переместить). Продолжить скан?',
        { ok: 'Сканировать' },
      );
      if (!ok) return;
    }
    await start('audio');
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
    void loadArtistImgStatus();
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
<Crumbs items={[{ title: 'Админка', href: '#/admin' }]} current="Сканер" />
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
      <!-- Left: directory chooser. Right: live info + all actions. -->
      <div class="tree">
        {#each roots as r (r.path)}
          <TreeNode name={r.name} path={r.path} {selectedPath} onSelect={pick} />
        {/each}
      </div>

      <div class="card dirpanel">
        {#if !selectedPath}
          <p class="muted">Выберите директорию слева.</p>
        {:else}
          <div class="dphead">
            <code class="dppath">{selectedPath}</code>
            <button class="link" on:click={() => pick(selectedPath)}>сбросить</button>
          </div>

          {#if dirInfo}
            <table class="counts">
              <tbody>
                <tr>
                  <td><Icon name="music" size={14} /> Аудио</td>
                  <td>{dirInfo.audio_indexed} / {dirInfo.audio_files}</td>
                  <td class="muted">добавлено / на диске</td>
                </tr>
                <tr>
                  <td><Icon name="film" size={14} /> Видео</td>
                  <td>{dirInfo.video_indexed} / {dirInfo.video_files}</td>
                  <td class="muted">добавлено / на диске</td>
                </tr>
              </tbody>
            </table>
          {/if}

          <label class="secassign">
            Раздел этой папки:
            <select bind:value={dirSectionId}>
              <option value="">— не назначен —</option>
              {#each sections as sec (sec.id)}
                <option value={sec.id}>{sec.domain === 'music' ? '♪' : '🎬'} {sec.name}</option>
              {/each}
            </select>
            <button on:click={assignSection} disabled={assignBusy}
              >{assignBusy ? 'Перенос…' : 'Переместить'}</button
            >
          </label>

          <div class="dpactions">
            <button
              class="primary"
              on:click={scanIntoSection}
              disabled={status.is_running || !dirSectionId}
              title={dirSectionId ? '' : 'Выберите раздел для папки выше'}
              >Сканировать в раздел</button
            >
            <button
              on:click={scanIntoCatalog}
              disabled={status.is_running}
              title="Аудио из папки попадёт в основной каталог (если папка не привязана к музыкальному разделу)"
              >Сканировать в каталог</button
            >
            <button on:click={() => (editingPath = selectedPath)} disabled={selectedCount === 0}
              >Редактировать мету</button
            >
            <button class="danger" on:click={purge} disabled={selectedCount === 0}
              >Вычистить из базы</button
            >
          </div>
        {/if}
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
      <button
        on:click={refreshMeta}
        disabled={status.is_running}
        title="Перечитать теги всех файлов и обновить базу на месте (без пересоздания)"
        >Актуализировать метаданные</button
      >
      <button
        on:click={runArtistImages}
        disabled={artistImg.running}
        title={`Загрузить портреты исполнителей (Deezer). Есть: ${artistImg.done}, без изображения: ${artistImg.pending}`}
        >Изображения исполнителей{#if artistImg.pending} ({artistImg.pending}){/if}</button
      >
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
<table class="failedtbl">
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
  .bar {
    display: flex;
    gap: var(--space-2);
    flex-wrap: wrap;
    margin-top: var(--space-3);
  }
  .picker {
    margin: var(--space-3) 0;
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--space-4);
    align-items: start;
  }
  @media (max-width: 768px) {
    .picker {
      grid-template-columns: 1fr;
    }
  }
  .tree {
    height: 55vh;
    min-height: 240px;
    max-height: 85vh;
    overflow: auto;
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    padding: var(--space-2);
    background: var(--bg-primary);
    resize: vertical;
  }
  .dirpanel {
    background: var(--bg-elevated);
    box-shadow: var(--shadow-1);
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }
  .dphead {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    justify-content: space-between;
  }
  .dppath {
    font-size: var(--fs-xs);
    word-break: break-all;
  }
  .counts {
    border-collapse: collapse;
  }
  .counts td {
    padding: var(--space-1) var(--space-3) var(--space-1) 0;
    border-bottom: none;
    font-size: var(--fs-sm);
  }
  .secassign {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--fs-sm);
    color: var(--text-secondary);
  }
  .dpactions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
  .danger {
    color: var(--danger);
  }
  .link {
    border: none;
    background: none;
    padding: 0;
    color: var(--accent);
    font-size: var(--fs-sm);
    cursor: pointer;
  }
  .link.danger {
    color: var(--danger);
  }
  .nsadd {
    display: flex;
    gap: var(--space-2);
    margin-bottom: var(--space-2);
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
    gap: var(--space-2);
    padding: var(--space-2) 0;
    border-bottom: 1px solid var(--border);
  }
  .nslist li:last-child {
    border-bottom: none;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  td {
    padding: var(--space-2) var(--space-3);
    border-bottom: 1px solid var(--border);
    font-size: var(--fs-sm);
  }
  .failedtbl {
    margin-top: var(--space-2);
  }
  .failedtbl tr:hover {
    background: var(--bg-secondary);
  }
  .failedtbl td:last-child {
    white-space: nowrap;
  }
</style>
