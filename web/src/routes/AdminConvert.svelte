<script lang="ts">
  // Админ → Конвертация: подготовка сырых видео в целевой формат проекта
  // (H.264+AAC MP4, см. internal/convert). Слева от жизни: список файлов с
  // поиском; «Подготовить…» пробит файл через ffprobe и открывает выбор
  // дорожек; очередь с прогресс-барами обновляется раз в 2 секунды.
  import { onMount, onDestroy } from 'svelte';
  import { api } from '../api/client';
  import Icon from '../lib/Icon.svelte';

  type Item = { id: string; title: string; path: string; ext: string; size: number; duration_seconds: number };
  type Stream = {
    index: number;
    type: string;
    codec: string;
    lang?: string;
    title?: string;
    channels?: number;
    width?: number;
    height?: number;
    pix_fmt?: string;
    bit_rate?: number;
    default: boolean;
    text_sub: boolean;
  };
  type Probe = { duration_seconds: number; size_bytes: number; format: string; streams: Stream[] };
  type Job = {
    id: string;
    title: string;
    src_path: string;
    status: string;
    progress: number;
    error?: string;
    log_tail?: string;
    src_bytes: number;
    out_bytes: number;
  };

  let items: Item[] = [];
  let jobs: Job[] = [];
  let encoders: string[] = ['libx264'];
  let q = '';
  let showAll = false; // по умолчанию — только кандидаты (не .mp4)
  let error = '';
  let poll: ReturnType<typeof setInterval> | null = null;
  let expandedLog = '';

  const GB = 1024 ** 3;
  const fmtBytes = (b: number) =>
    b >= GB ? (b / GB).toFixed(2) + ' ГБ' : (b / 1024 ** 2).toFixed(0) + ' МБ';
  const fmtDur = (s: number) => (s >= 3600 ? `${Math.floor(s / 3600)}ч ${Math.floor((s % 3600) / 60)}м` : `${Math.floor(s / 60)}м`);

  async function loadItems() {
    try {
      const params: Record<string, string> = {};
      if (q) params.q = q;
      if (showAll) params.all = '1';
      const res = await api.get<{ data: Item[] }>('/admin/convert/items', params);
      items = res.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  }
  async function loadJobs() {
    try {
      const res = await api.get<{ data: Job[] }>('/admin/convert/jobs');
      jobs = res.data ?? [];
    } catch {
      /* очередь недоступна — покажет следующий тик */
    }
  }
  let debounce: ReturnType<typeof setTimeout>;
  function onSearch() {
    clearTimeout(debounce);
    debounce = setTimeout(loadItems, 300);
  }

  onMount(async () => {
    void loadItems();
    void loadJobs();
    try {
      const res = await api.get<{ encoders: string[] }>('/admin/convert/encoders');
      encoders = res.encoders ?? ['libx264'];
    } catch {
      /* останется libx264 */
    }
    poll = setInterval(loadJobs, 2000);
  });
  onDestroy(() => poll && clearInterval(poll));

  // ── Диалог подготовки ────────────────────────────────────────────────
  let dlgItem: Item | null = null;
  let probe: Probe | null = null;
  let probing = false;
  let audioSel: { index: number; on: boolean; mode: 'copy' | 'aac'; def: boolean }[] = [];
  let subSel: { index: number; on: boolean }[] = [];
  let burnIndex = -1; // -1 = не вшивать
  let encoder = 'libx264';
  let crf = 20;
  let keepOriginal = true;
  let queueing = false;

  $: videoStream = probe?.streams.find((s) => s.type === 'video') ?? null;
  $: audioStreams = probe?.streams.filter((s) => s.type === 'audio') ?? [];
  $: subStreams = probe?.streams.filter((s) => s.type === 'subtitle') ?? [];
  $: defIdx = audioSel.find((a) => a.def)?.index;
  $: defStream = audioStreams.find((s) => s.index === defIdx);
  $: defForcedAAC =
    !!defStream && audioSel.find((a) => a.def)?.mode === 'copy' && !['aac', 'mp3'].includes(defStream.codec);

  function streamLabel(s: Stream): string {
    const bits: string[] = [s.codec];
    if (s.channels) bits.push(s.channels === 2 ? 'стерео' : `${s.channels}ch`);
    if (s.lang) bits.push(s.lang);
    if (s.title) bits.push(s.title);
    return bits.join(' · ');
  }

  async function openDialog(it: Item) {
    dlgItem = it;
    probe = null;
    probing = true;
    error = '';
    try {
      probe = await api.get<Probe>('/admin/convert/probe', { item: it.id });
      const audio = probe.streams.filter((s) => s.type === 'audio');
      const defaultIdx = (audio.find((s) => s.lang === 'rus') ?? audio.find((s) => s.default) ?? audio[0])?.index;
      audioSel = audio.map((s) => ({ index: s.index, on: true, mode: 'copy', def: s.index === defaultIdx }));
      // Субтитры: текстовые берём ВСЕ по умолчанию.
      subSel = probe.streams.filter((s) => s.type === 'subtitle' && s.text_sub).map((s) => ({ index: s.index, on: true }));
      burnIndex = -1;
      encoder = encoders[0];
      crf = 20;
      keepOriginal = true;
    } catch (e) {
      error = (e as Error).message;
      dlgItem = null;
    } finally {
      probing = false;
    }
  }

  function setDefault(index: number) {
    audioSel = audioSel.map((a) => ({ ...a, def: a.index === index, on: a.index === index ? true : a.on }));
  }

  async function enqueue() {
    if (!dlgItem || queueing) return;
    queueing = true;
    try {
      await api.post('/admin/convert/jobs', {
        item_id: dlgItem.id,
        opts: {
          encoder,
          crf,
          audio: audioSel.filter((a) => a.on).map((a) => ({ index: a.index, mode: a.mode, default: a.def })),
          subs: subSel.filter((s) => s.on).map((s) => s.index),
          burn_sub_index: burnIndex >= 0 ? burnIndex : undefined,
          keep_original: keepOriginal,
        },
      });
      dlgItem = null;
      void loadJobs();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      queueing = false;
    }
  }

  async function cancelJob(id: string) {
    await api.del('/admin/convert/jobs/' + id);
    void loadJobs();
  }

  const statusLabel: Record<string, string> = {
    queued: 'в очереди',
    running: 'конвертируется',
    done: 'готово',
    error: 'ошибка',
    cancelled: 'отменено',
  };
</script>

<h1>Конвертация видео</h1>
<p class="muted intro">
  Целевой формат: H.264 + AAC в MP4 — играет на любом устройстве и в raw-режиме, и через HLS. Выбранные
  аудиодорожки копируются без потерь; дорожка по умолчанию при необходимости приводится к AAC (иначе она
  нема в браузере). Текстовые субтитры переносятся все; одну (включая графическую) можно вшить в кадр.
</p>
{#if error}<p class="err">{error}</p>{/if}

{#if jobs.length}
  <h2>Очередь</h2>
  <div class="jobs">
    {#each jobs as j (j.id)}
      <div class="job card">
        <div class="jrow">
          <span class="jtitle">{j.title || j.src_path}</span>
          <span class="jstatus {j.status}">{statusLabel[j.status] ?? j.status}</span>
          {#if j.status === 'queued' || j.status === 'running'}
            <button class="jcancel" title="Отменить" on:click={() => cancelJob(j.id)}><Icon name="x" size={14} /></button>
          {/if}
        </div>
        {#if j.status === 'running' || j.status === 'queued'}
          <div class="bar"><div class="fill" style={`width:${Math.round(j.progress * 100)}%`}></div></div>
          <div class="jmeta muted">{Math.round(j.progress * 100)}%{#if j.src_bytes} · исходник {fmtBytes(j.src_bytes)}{/if}</div>
        {:else if j.status === 'done'}
          <div class="jmeta muted">
            {fmtBytes(j.src_bytes)} → {fmtBytes(j.out_bytes)}
            {#if j.src_bytes && j.out_bytes}({Math.round((1 - j.out_bytes / j.src_bytes) * 100)}% экономии){/if}
          </div>
        {:else if j.error}
          <div class="jerr">{j.error.split('\n')[0]}</div>
          {#if j.log_tail || j.error.includes('\n')}
            <button class="loglink" on:click={() => (expandedLog = expandedLog === j.id ? '' : j.id)}>
              {expandedLog === j.id ? 'скрыть лог' : 'показать лог'}
            </button>
            {#if expandedLog === j.id}<pre class="log">{j.error}\n{j.log_tail}</pre>{/if}
          {/if}
        {/if}
      </div>
    {/each}
  </div>
{/if}

<h2>Файлы</h2>
<div class="filters">
  <input class="search" type="search" placeholder="Фильтр по названию или пути" bind:value={q} on:input={onSearch} />
  <label class="showall">
    <input type="checkbox" bind:checked={showAll} on:change={loadItems} />
    показать и MP4 (например, для HEVC внутри mp4)
  </label>
</div>
<div class="files">
  {#each items as it (it.id)}
    <div class="frow">
      <span class="ext" class:mp4={it.ext === 'mp4'}>{it.ext || '?'}</span>
      <span class="ftitle" title={it.path}>{it.title}</span>
      <span class="fmeta muted">{fmtBytes(it.size)}{#if it.duration_seconds} · {fmtDur(it.duration_seconds)}{/if}</span>
      <button on:click={() => openDialog(it)}>Подготовить…</button>
    </div>
  {/each}
  {#if !items.length}
    <p class="muted">
      {#if showAll}Ничего не найдено.{:else}Кандидатов нет — всё уже в MP4. Файлы в mp4-контейнере можно
        увидеть галкой «показать и MP4».{/if}
    </p>
  {/if}
</div>

{#if dlgItem}
  <div class="scrim" role="presentation" on:click={(e) => e.target === e.currentTarget && (dlgItem = null)}>
    <div class="dlg" role="dialog" aria-label="Параметры конвертации">
      <h3>{dlgItem.title}</h3>
      {#if probing}
        <p class="muted">Анализ файла…</p>
      {:else if probe}
        {#if videoStream}
          <p class="vinfo muted">
            Видео: {videoStream.codec} {videoStream.width}×{videoStream.height}
            {videoStream.pix_fmt}{#if videoStream.bit_rate} · {(videoStream.bit_rate / 1e6).toFixed(1)} Мбит/с{/if}
            · {fmtBytes(probe.size_bytes)}
          </p>
        {/if}

        <h4>Аудиодорожки</h4>
        <table class="tracks">
          <thead><tr><th></th><th>Дорожка</th><th>Режим</th><th>По умолчанию</th></tr></thead>
          <tbody>
            {#each audioSel as sel (sel.index)}
              {@const s = audioStreams.find((st) => st.index === sel.index)}
              {#if s}
                <tr>
                  <td><input type="checkbox" bind:checked={sel.on} disabled={sel.def} /></td>
                  <td>{streamLabel(s)}</td>
                  <td>
                    <select bind:value={sel.mode} disabled={!sel.on}>
                      <option value="copy">копия (макс. качество)</option>
                      <option value="aac">AAC</option>
                    </select>
                  </td>
                  <td><input type="radio" name="defaudio" checked={sel.def} on:change={() => setDefault(sel.index)} /></td>
                </tr>
              {/if}
            {/each}
          </tbody>
        </table>
        {#if defForcedAAC}
          <p class="note">Дорожка по умолчанию ({defStream?.codec}) не играет в браузере как есть — она будет
            перекодирована в AAC {defStream && (defStream.channels ?? 2) > 2 ? '448' : '256'} кбит/с. Остальные копируются без потерь.</p>
        {/if}

        <h4>Субтитры</h4>
        {#if subStreams.length}
          {#each subSel as sel (sel.index)}
            {@const s = subStreams.find((st) => st.index === sel.index)}
            {#if s}
              <label class="subrow">
                <input type="checkbox" bind:checked={sel.on} />
                {streamLabel(s)}
              </label>
            {/if}
          {/each}
          {#each subStreams.filter((st) => !st.text_sub) as s (s.index)}
            <label class="subrow">
              <input type="checkbox" disabled />
              {streamLabel(s)} <span class="muted">(графические — только вшить)</span>
            </label>
          {/each}
          <label class="burn">
            Вшить в видеопоток:
            <select bind:value={burnIndex}>
              <option value={-1}>не вшивать</option>
              {#each subStreams as s (s.index)}
                <option value={s.index}>{streamLabel(s)}</option>
              {/each}
            </select>
          </label>
        {:else}
          <p class="muted">Дорожек субтитров нет.</p>
        {/if}

        <h4>Кодирование</h4>
        <div class="encrow">
          <label>
            Кодер
            <select bind:value={encoder}>
              {#each encoders as e (e)}
                <option value={e}>{e === 'libx264' ? 'CPU (libx264)' : e}</option>
              {/each}
            </select>
          </label>
          <label>CRF <input class="nospin" type="number" min="14" max="30" bind:value={crf} /></label>
          <label class="keep"><input type="checkbox" bind:checked={keepOriginal} /> сохранить оригинал (.orig)</label>
        </div>

        <div class="dlgfoot">
          <button class="primary" disabled={queueing || !audioSel.some((a) => a.on)} on:click={enqueue}>В очередь</button>
          <button on:click={() => (dlgItem = null)}>Отмена</button>
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .intro {
    max-width: 760px;
    font-size: 0.9rem;
  }
  .filters {
    display: flex;
    align-items: center;
    gap: 1rem;
    flex-wrap: wrap;
    margin-bottom: 0.7rem;
  }
  .search {
    width: min(100%, 420px);
  }
  .showall {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    font-size: 0.85rem;
    color: var(--text-secondary);
  }
  .files {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }
  .frow {
    display: flex;
    align-items: center;
    gap: 0.7rem;
    padding: 0.4rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
  }
  .ext {
    flex: 0 0 auto;
    font-size: 0.72rem;
    text-transform: uppercase;
    padding: 0.1rem 0.45rem;
    border-radius: var(--radius-xs);
    background: var(--warning);
    color: #000;
  }
  .ext.mp4 {
    background: var(--bg-secondary);
    color: var(--text-secondary);
  }
  .ftitle {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .fmeta {
    flex: 0 0 auto;
    font-size: 0.85rem;
  }
  .jobs {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .job {
    padding: 0.6rem 0.8rem;
  }
  .jrow {
    display: flex;
    align-items: center;
    gap: 0.6rem;
  }
  .jtitle {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
  }
  .jstatus {
    font-size: 0.8rem;
    padding: 0.1rem 0.55rem;
    border-radius: var(--radius-pill);
    background: var(--bg-primary);
    color: var(--text-secondary);
  }
  .jstatus.running {
    color: var(--accent);
  }
  .jstatus.done {
    color: var(--success);
  }
  .jstatus.error {
    color: var(--danger);
  }
  .jcancel {
    border: none;
    background: none;
    color: var(--text-secondary);
    padding: 0.2rem;
  }
  .jcancel:hover {
    color: var(--danger);
  }
  .bar {
    height: 8px;
    border-radius: var(--radius-pill);
    background: var(--bg-primary);
    overflow: hidden;
    margin-top: 0.45rem;
  }
  .fill {
    height: 100%;
    background: var(--accent);
    transition: width 0.6s linear;
  }
  .jmeta {
    font-size: 0.8rem;
    margin-top: 0.25rem;
  }
  .jerr {
    color: var(--danger);
    font-size: 0.85rem;
    margin-top: 0.3rem;
  }
  .loglink {
    border: none;
    background: none;
    color: var(--accent);
    padding: 0;
    font-size: 0.8rem;
  }
  .log {
    max-height: 240px;
    overflow: auto;
    background: var(--bg-primary);
    border-radius: var(--radius-sm);
    padding: 0.5rem;
    font-size: 0.72rem;
    white-space: pre-wrap;
  }
  .scrim {
    position: fixed;
    inset: 0;
    z-index: var(--z-modal);
    background: var(--scrim);
    display: grid;
    place-items: center;
    padding: 1rem;
  }
  .dlg {
    width: min(94vw, 640px);
    max-height: 90vh;
    overflow-y: auto;
    background: var(--bg-primary);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 1rem 1.2rem;
  }
  .dlg h3 {
    margin-top: 0;
  }
  .dlg h4 {
    margin: 0.9rem 0 0.4rem;
  }
  .vinfo {
    font-size: 0.85rem;
  }
  .tracks {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.9rem;
  }
  .tracks th {
    text-align: left;
    font-size: 0.75rem;
    color: var(--text-secondary);
    font-weight: 400;
    padding: 0.15rem 0.4rem;
  }
  .tracks td {
    padding: 0.25rem 0.4rem;
    border-top: 1px solid var(--border);
  }
  .note {
    font-size: 0.82rem;
    color: var(--warning);
    margin: 0.4rem 0 0;
  }
  .subrow {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    padding: 0.15rem 0;
    font-size: 0.9rem;
  }
  .burn {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-top: 0.45rem;
    font-size: 0.9rem;
  }
  .encrow {
    display: flex;
    align-items: center;
    gap: 1rem;
    flex-wrap: wrap;
    font-size: 0.9rem;
  }
  .encrow label {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }
  .encrow input[type='number'] {
    width: 4.2rem;
  }
  .dlgfoot {
    display: flex;
    gap: 0.6rem;
    justify-content: flex-end;
    margin-top: 1rem;
  }
</style>
