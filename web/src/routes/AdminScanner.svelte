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

  // ── Unified job queue (scan / meta refresh / BPM / artist images) ──
  interface Job {
    id: string;
    kind: 'scan' | 'refresh_meta' | 'bpm' | 'essentia' | 'ml' | 'artist_images' | 'cleanup' | 'dedupe' | 'series_covers';
    path?: string;
    kinds?: string[];
    status: 'queued' | 'running' | 'done' | 'failed' | 'cancelled';
    error?: string;
    note?: string;
    enqueued_at: string;
    started_at?: string;
    finished_at?: string;
  }
  let jobsSnap: { running: Job | null; pending: Job[]; history: Job[] } = {
    running: null,
    pending: [],
    history: [],
  };
  let showHistory = false;
  const KIND_LABEL: Record<Job['kind'], string> = {
    scan: 'Сканирование',
    refresh_meta: 'Актуализация меты',
    bpm: 'Анализ BPM',
    essentia: 'Аудио-дескрипторы',
    ml: 'ML-эмбеддинги',
    series_covers: 'Постеры сериалов',
    artist_images: 'Портреты исполнителей',
    cleanup: 'Очистка каталога',
    dedupe: 'Вычистка дубликатов',
  };
  const STATUS_LABEL: Record<Job['status'], string> = {
    queued: 'в очереди',
    running: 'выполняется',
    done: 'готово',
    failed: 'ошибка',
    cancelled: 'отменено',
  };
  function jobTarget(j: Job): string {
    if (!j.path) return 'вся библиотека';
    const parts = j.path.split('/');
    return '…/' + parts.slice(-2).join('/');
  }
  function jobDuration(j: Job): string {
    if (!j.started_at || !j.finished_at) return '';
    const sec = Math.max(0, (new Date(j.finished_at).getTime() - new Date(j.started_at).getTime()) / 1000);
    if (sec < 90) return `${Math.round(sec)} с`;
    return `${Math.round(sec / 60)} мин`;
  }
  async function loadJobs() {
    try {
      jobsSnap = await api.get('/admin/jobs');
    } catch {
      /* keep the previous snapshot */
    }
  }
  async function enqueue(kind: Job['kind'], path = '', kinds: string[] = []) {
    try {
      await api.post('/admin/jobs', { kind, path, kinds });
    } catch (e) {
      await alertModal('Не удалось поставить задачу: ' + (e as Error).message);
    }
    await loadJobs();
  }
  async function cancelJob(id: string) {
    try {
      await api.del(`/admin/jobs/${id}`);
    } catch {
      /* gone already */
    }
    await Promise.all([loadJobs(), loadStatus()]);
  }
  // BPM progress while a bpm job runs.
  let bpmStat: { running: boolean; done: number; total: number } | null = null;
  async function maybeLoadBpm() {
    if (jobsSnap.running?.kind !== 'bpm') {
      bpmStat = null;
      return;
    }
    try {
      bpmStat = await api.get('/admin/bpm/status');
    } catch {
      /* optional */
    }
  }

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
  async function refreshMeta(path = '') {
    const what = path ? 'файлов этой папки' : 'всех файлов';
    if (
      !(await confirmModal(
        `Перечитать теги ${what} и обновить данные в базе на месте?\n` +
          'ID треков, история, избранное и плейлисты сохраняются.',
        { ok: 'В очередь' },
      ))
    )
      return;
    await enqueue('refresh_meta', path);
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
    await enqueue('artist_images');
    await loadArtistImgStatus();
  }

  async function start(type: 'audio' | 'video' | 'all') {
    await enqueue('scan', selectedPath, type === 'all' ? [] : [type]);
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
    if (jobsSnap.running) {
      await cancelJob(jobsSnap.running.id);
      return;
    }
    await api.post('/admin/scan/stop'); // a scan started outside the queue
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
    loadJobs();
    loadFailed();
    loadRoots();
    loadNoSplit();
    loadSections();
    timer = setInterval(async () => {
      await Promise.all([loadStatus(), loadJobs()]);
      await maybeLoadBpm();
    }, 2000);
  });
  onDestroy(() => clearInterval(timer));
</script>

<h1>Обслуживание</h1>
<Crumbs items={[{ title: 'Админка', href: '#/admin' }]} current="Обслуживание" />
{#if error}<p class="err">{error}</p>{/if}

{#if status}
  <div class="card jobspanel">
    <div class="jobshead">
      <h2>Процессы</h2>
      <div class="jobactions">
        <span class="scopelbl muted">Вся библиотека:</span>
        <button on:click={() => enqueue('scan')} title="Полный скан всей библиотеки">Сканировать</button>
        <button on:click={() => refreshMeta()} title="Перечитать теги всех файлов, обновить базу на месте"
          >Актуализировать мету</button
        >
        <button on:click={() => enqueue('bpm')} title="Посчитать BPM трекам без него">BPM</button>
        <button on:click={() => enqueue('essentia')} title="Посчитать аудио-дескрипторы Essentia (danceability, тональность, громкость) — если установлен экстрактор">Дескрипторы</button>
        <button on:click={() => enqueue('ml')} title="Посчитать ML-эмбеддинги (похожесть по звучанию, MusiCNN) — если установлен анализатор">ML-эмбеддинги</button>
        <button on:click={() => enqueue('series_covers')} title="Найти постеры сериалов и их сезонов без обложек (TVMaze, бесплатно)">Постеры сериалов</button>
        <button on:click={runArtistImages} title="Загрузить портреты исполнителей (Deezer)">
          Портреты{#if artistImg.pending} ({artistImg.pending}){/if}
        </button>
        <button
          on:click={() => enqueue('cleanup')}
          title="Слить сущности с ОДИНАКОВЫМИ НАЗВАНИЯМИ (исполнители/альбомы/жанры) и удалить пустые. Файлы не трогаются."
          >Очистка каталога</button
        >
        <a
          class="btnlike"
          href="#/admin/duplicates"
          title="Найти ОДИНАКОВЫЕ ФАЙЛЫ (по содержимому) в разных папках и скрыть лишние копии"
          >Дубликаты файлов…</a
        >
        <a
          class="btnlike"
          href="#/admin/unidentified"
          title="Треки с неполной метой: без исполнителя/альбома или с заглушками «(Unknown …)»"
          >Неопознанные треки…</a
        >
      </div>
    </div>

    {#if jobsSnap.running}
      {@const j = jobsSnap.running}
      <div class="jobrow running">
        <span class="pill run">{STATUS_LABEL[j.status]}</span>
        <span class="jlabel">{KIND_LABEL[j.kind]}</span>
        <span class="jtarget muted" title={j.path || ''}>{jobTarget(j)}</span>
        <span class="jprogress">
          {#if (j.kind === 'scan' || j.kind === 'refresh_meta') && status.is_running}
            <span class="bar"><span class="fill" style={`width:${status.progress_percent.toFixed(0)}%`}></span></span>
            <span class="muted pct">{status.progress_percent.toFixed(0)}%{#if status.current_root} · {status.current_root}{/if}</span>
          {:else if j.kind === 'bpm' && bpmStat?.total}
            <span class="bar"><span class="fill" style={`width:${Math.round((bpmStat.done / bpmStat.total) * 100)}%`}></span></span>
            <span class="muted pct">{bpmStat.done} / {bpmStat.total}</span>
          {:else}
            <span class="muted pct">выполняется…</span>
          {/if}
        </span>
        <button class="jcancel" title="Остановить эту задачу" on:click={() => cancelJob(j.id)}
          ><Icon name="x" size={14} /></button
        >
      </div>
    {/if}

    {#each jobsSnap.pending as j, i (j.id)}
      <div class="jobrow">
        <span class="pill">№{i + 1} {STATUS_LABEL[j.status]}</span>
        <span class="jlabel">{KIND_LABEL[j.kind]}</span>
        <span class="jtarget muted" title={j.path || ''}>{jobTarget(j)}</span>
        <span class="jprogress"></span>
        <button class="jcancel" title="Убрать из очереди" on:click={() => cancelJob(j.id)}
          ><Icon name="x" size={14} /></button
        >
      </div>
    {/each}

    {#if !jobsSnap.running && !jobsSnap.pending.length && status.is_running}
      <!-- A scan started outside the queue (API/legacy) — still visible and stoppable. -->
      <div class="jobrow running">
        <span class="pill run">выполняется</span>
        <span class="jlabel">Сканирование</span>
        <span class="jtarget muted">{status.current_root || ''}</span>
        <span class="jprogress">
          <span class="bar"><span class="fill" style={`width:${status.progress_percent.toFixed(0)}%`}></span></span>
          <span class="muted pct">{status.progress_percent.toFixed(0)}%</span>
        </span>
        <button class="jcancel" title="Остановить" on:click={stop}><Icon name="x" size={14} /></button>
      </div>
    {:else if !jobsSnap.running && !jobsSnap.pending.length}
      <p class="muted idle">Нет активных задач. Поставьте работу для всей библиотеки кнопками выше или для папки — в панели справа.</p>
    {/if}

    {#if jobsSnap.history.length}
      <button class="link histtoggle" on:click={() => (showHistory = !showHistory)}>
        <Icon name={showHistory ? 'chevron-down' : 'chevron-right'} size={13} />
        Завершённые ({jobsSnap.history.length})
      </button>
      {#if showHistory}
        {#each jobsSnap.history as j (j.id)}
          <div class="jobrow hist">
            <span class="pill" class:ok={j.status === 'done'} class:fail={j.status === 'failed'}
              >{STATUS_LABEL[j.status]}</span
            >
            <span class="jlabel">{KIND_LABEL[j.kind]}</span>
            <span class="jtarget muted" title={j.path || ''}>{jobTarget(j)}</span>
            <span class="jprogress muted pct" title={j.note || j.error || ''}>
              {#if j.error}{j.error}{:else if j.note}{j.note}{:else}{jobDuration(j)}{/if}
            </span>
          </div>
        {/each}
      {/if}
    {/if}
    <p class="muted errcount">Ошибок файлов: {status.failed_count}</p>
  </div>

  <div class="card">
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
            <button
              on:click={() => refreshMeta(selectedPath)}
              disabled={selectedCount === 0}
              title="Перечитать теги файлов этой папки и обновить базу на месте (в очередь)"
              >Актуализировать мету папки</button
            >
            <button
              on:click={() => enqueue('bpm', selectedPath)}
              disabled={selectedCount === 0}
              title="Посчитать BPM трекам этой папки, у которых его нет (в очередь)"
              >BPM папки</button
            >
            <button
              on:click={() => enqueue('essentia', selectedPath)}
              disabled={selectedCount === 0}
              title="Посчитать аудио-дескрипторы Essentia для треков этой папки (в очередь)"
              >Дескрипторы папки</button
            >
            <button
              on:click={() => enqueue('ml', selectedPath)}
              disabled={selectedCount === 0}
              title="Посчитать ML-эмбеддинги для треков этой папки (в очередь)"
              >ML папки</button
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
    margin-bottom: var(--space-4);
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
  /* ── Processes panel ── */
  .jobspanel {
    margin-bottom: var(--space-4);
    background: var(--bg-elevated);
    box-shadow: var(--shadow-1);
  }
  .jobshead {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    flex-wrap: wrap;
    margin-bottom: var(--space-2);
  }
  .jobshead h2 {
    margin: 0;
    font-size: var(--fs-base);
  }
  .jobactions {
    display: flex;
    gap: var(--space-2);
    flex-wrap: wrap;
    align-items: center;
  }
  .scopelbl {
    font-size: var(--fs-xs);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .btnlike {
    display: inline-flex;
    align-items: center;
    padding: 0.4rem 0.8rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    background: var(--bg-elevated);
    color: var(--text-primary);
    text-decoration: none;
  }
  .btnlike:hover {
    background: var(--bg-secondary);
    color: var(--text-primary);
  }
  .jobrow {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    padding: 0.45rem 0.25rem;
    border-top: 1px solid var(--border);
    min-width: 0;
  }
  .jobrow .pill {
    flex: 0 0 auto;
    font-size: var(--fs-xs);
    padding: 0.1rem 0.5rem;
    border-radius: var(--radius-pill);
    background: var(--bg-secondary);
    color: var(--text-secondary);
    white-space: nowrap;
  }
  .jobrow .pill.run {
    background: color-mix(in srgb, var(--accent) 15%, transparent);
    color: var(--accent);
  }
  .jobrow .pill.ok {
    background: color-mix(in srgb, var(--success) 15%, transparent);
    color: var(--success);
  }
  .jobrow .pill.fail {
    background: color-mix(in srgb, var(--danger) 15%, transparent);
    color: var(--danger);
  }
  .jlabel {
    font-weight: var(--weight-semibold);
    flex: 0 0 auto;
  }
  .jtarget {
    font-size: var(--fs-sm);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 26ch;
  }
  .jprogress {
    flex: 1;
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-width: 0;
    justify-content: flex-end;
  }
  .jprogress .bar {
    flex: 1;
    max-width: 260px;
    height: 6px;
    border-radius: var(--radius-pill);
    background: var(--bg-secondary);
    overflow: hidden;
  }
  .jprogress .fill {
    display: block;
    height: 100%;
    background: var(--accent);
    border-radius: var(--radius-pill);
    transition: width 0.4s ease;
  }
  .jprogress .pct {
    font-size: var(--fs-xs);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 32ch;
  }
  .jcancel {
    flex: 0 0 auto;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0.25rem;
    min-width: 28px;
    min-height: 28px;
    border-radius: var(--radius-pill);
    background: none;
    border: 1px solid var(--border);
    color: var(--text-secondary);
  }
  .jcancel:hover {
    color: var(--danger);
    border-color: var(--danger);
    background: none;
  }
  .jobrow.hist {
    opacity: 0.85;
  }
  .idle {
    border-top: 1px solid var(--border);
    padding-top: var(--space-2);
    margin: 0;
  }
  .histtoggle {
    border: none;
    background: none;
    color: var(--text-secondary);
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    padding: 0.35rem 0;
    font-size: var(--fs-sm);
  }
  .histtoggle:hover {
    color: var(--text-primary);
  }
  .errcount {
    margin: var(--space-2) 0 0;
    font-size: var(--fs-xs);
  }
</style>
