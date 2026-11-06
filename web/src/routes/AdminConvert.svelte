<script lang="ts">
  // Админ → Конвертация: выбрать в медиатеке ЛЮБЫЕ сырые аудио/видеофайлы
  // (файловый браузер — видно и то, что не попало в каталог), указать куда и
  // с какими параметрами сконвертировать — одиночно (детальный выбор дорожек
  // через ffprobe) или пачкой (авто-правила: все дорожки copy, default по
  // приоритету языков, все текстовые сабы). Очередь со статус-барами сверху.
  import { onMount, onDestroy } from 'svelte';
  import { api } from '../api/client';
  import Icon from '../lib/Icon.svelte';

  type FsEntry = { name: string; path: string; size?: number; ext?: string; media?: boolean };
  type Fs = { path: string; parent?: string; roots: FsEntry[]; dirs: FsEntry[]; files: FsEntry[] };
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

  const VIDEO_EXT = new Set(['mkv', 'avi', 'mp4', 'm4v', 'mov', 'wmv', 'flv', 'webm', 'ts', 'mpg', 'mpeg', 'vob', '3gp']);

  let fs: Fs = { path: '', roots: [], dirs: [], files: [] };
  let jobs: Job[] = [];
  let encoders: string[] = ['libx264'];
  let selected = new Map<string, FsEntry>();
  let error = '';
  let notice = '';
  let poll: ReturnType<typeof setInterval> | null = null;
  let expandedLog = '';

  const GB = 1024 ** 3;
  const fmtBytes = (b: number) => (b >= GB ? (b / GB).toFixed(2) + ' ГБ' : (b / 1024 ** 2).toFixed(0) + ' МБ');

  async function nav(path: string) {
    try {
      fs = await api.get<Fs>('/admin/convert/fs', path ? { path } : undefined);
      error = '';
    } catch (e) {
      error = (e as Error).message;
    }
  }
  async function loadJobs() {
    try {
      jobs = (await api.get<{ data: Job[] }>('/admin/convert/jobs')).data ?? [];
    } catch {
      /* следующий тик */
    }
  }
  onMount(async () => {
    void nav('');
    void dstNav(''); // правая панель «Назначение» — сразу с корнями
    void loadJobs();
    try {
      encoders = (await api.get<{ encoders: string[] }>('/admin/convert/encoders')).encoders ?? ['libx264'];
    } catch {
      /* останется libx264 */
    }
    poll = setInterval(loadJobs, 2000);
  });
  onDestroy(() => poll && clearInterval(poll));

  // Хлебные крошки: сегменты пути от корня (общая функция для источника и цели).
  function buildCrumbs(f: Fs): { name: string; path: string }[] {
    if (!f.path) return [];
    const root = f.roots.find((r) => f.path === r.path || f.path.startsWith(r.path + '/'));
    if (!root) return [{ name: f.path, path: f.path }];
    const out = [{ name: root.name, path: root.path }];
    const rest = f.path.slice(root.path.length).split('/').filter(Boolean);
    let acc = root.path;
    for (const seg of rest) {
      acc += '/' + seg;
      out.push({ name: seg, path: acc });
    }
    return out;
  }
  $: crumbs = buildCrumbs(fs);

  function toggle(f: FsEntry) {
    if (selected.has(f.path)) selected.delete(f.path);
    else selected.set(f.path, f);
    selected = selected;
  }

  // «Выбрать всё»: все медиафайлы открытой папки как источник.
  $: dirMediaFiles = fs.files.filter((f) => f.media);
  $: allDirSelected = dirMediaFiles.length > 0 && dirMediaFiles.every((f) => selected.has(f.path));
  function toggleSelectAllDir() {
    if (allDirSelected) for (const f of dirMediaFiles) selected.delete(f.path);
    else for (const f of dirMediaFiles) selected.set(f.path, f);
    selected = selected;
  }
  $: selArr = [...selected.values()];
  $: selBytes = selArr.reduce((s, f) => s + (f.size ?? 0), 0);
  $: selVideo = selArr.filter((f) => VIDEO_EXT.has(f.ext ?? ''));
  $: selAudio = selArr.filter((f) => !VIDEO_EXT.has(f.ext ?? ''));

  // ── Диалог параметров ────────────────────────────────────────────────
  let dlgOpen = false;
  let detailed = false; // один видеофайл → детальный выбор дорожек
  let probe: Probe | null = null;
  let probing = false;
  let audioSel: { index: number; on: boolean; mode: 'copy' | 'aac'; def: boolean }[] = [];
  let subSel: { index: number; on: boolean }[] = [];
  let burnIndex = -1;
  let encoder = 'libx264';
  let crf = 20;
  let langPriority = 'rus,eng';
  let audioTarget: 'flac' | 'mp3' | 'm4a' = 'flac';
  let dstMode: 'inplace' | 'dir' = 'inplace';
  let dstDir = '';
  let keepOriginal = true;
  let queueing = false;

  // ── Интерактивный выбор папки назначения ─────────────────────────────
  let dstFs: Fs = { path: '', roots: [], dirs: [], files: [] };
  let newDirName = '';
  let dstBusy = false;
  $: dstCrumbs = buildCrumbs(dstFs);
  async function dstNav(path: string) {
    try {
      dstFs = await api.get<Fs>('/admin/convert/fs', path ? { path } : undefined);
      if (dstFs.path) dstDir = dstFs.path; // открытая папка = папка назначения
      error = '';
    } catch (e) {
      error = (e as Error).message;
    }
  }
  async function createDir() {
    const name = newDirName.trim();
    if (!name || !dstFs.path || dstBusy) return;
    dstBusy = true;
    try {
      const res = await api.post<{ path: string }>('/admin/convert/mkdir', { parent: dstFs.path, name });
      newDirName = '';
      await dstNav(res.path); // сразу заходим в созданную папку и выбираем её
    } catch (e) {
      error = (e as Error).message;
    } finally {
      dstBusy = false;
    }
  }

  $: videoStream =
    probe?.streams.find((s) => s.type === 'video' && !['mjpeg', 'png', 'bmp', 'gif'].includes(s.codec)) ?? null;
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

  async function openDialog() {
    if (!selArr.length) return;
    detailed = selArr.length === 1 && VIDEO_EXT.has(selArr[0].ext ?? '');
    encoder = encoders[0];
    crf = 20;
    // Если справа открыта папка — по умолчанию конвертируем В неё, иначе на месте.
    dstMode = dstDir ? 'dir' : 'inplace';
    keepOriginal = true;
    probe = null;
    dlgOpen = true;
    if (detailed) {
      probing = true;
      try {
        probe = await api.get<Probe>('/admin/convert/probe', { path: selArr[0].path });
        const audio = probe.streams.filter((s) => s.type === 'audio');
        const langs = langPriority.split(',').map((l) => l.trim().toLowerCase());
        const byLang = langs.map((l) => audio.find((s) => (s.lang ?? '').toLowerCase() === l)).find(Boolean);
        const defaultIdx = (byLang ?? audio.find((s) => s.default) ?? audio[0])?.index;
        audioSel = audio.map((s) => ({ index: s.index, on: true, mode: 'copy', def: s.index === defaultIdx }));
        subSel = probe.streams
          .filter((s) => s.type === 'subtitle' && s.text_sub)
          .map((s) => ({ index: s.index, on: true }));
        burnIndex = -1;
      } catch (e) {
        error = (e as Error).message;
        dlgOpen = false;
      } finally {
        probing = false;
      }
    }
  }

  function setDefault(index: number) {
    audioSel = audioSel.map((a) => ({ ...a, def: a.index === index, on: a.index === index ? true : a.on }));
  }

  async function enqueue() {
    if (queueing) return;
    queueing = true;
    error = '';
    try {
      const base = {
        encoder,
        crf,
        audio_target: audioTarget,
        dst_dir: dstMode === 'dir' ? dstDir : undefined,
        keep_original: keepOriginal,
      };
      const opts = detailed
        ? {
            ...base,
            audio: audioSel.filter((a) => a.on).map((a) => ({ index: a.index, mode: a.mode, default: a.def })),
            subs: subSel.filter((s) => s.on).map((s) => s.index),
            burn_sub_index: burnIndex >= 0 ? burnIndex : undefined,
          }
        : {
            ...base,
            auto: true,
            lang_priority: langPriority
              .split(',')
              .map((l) => l.trim())
              .filter(Boolean),
          };
      const res = await api.post<{ created: number; skipped: string[] }>('/admin/convert/jobs', {
        paths: selArr.map((f) => f.path),
        opts,
      });
      notice = `В очередь: ${res.created}` + (res.skipped?.length ? ` · пропущено: ${res.skipped.join('; ')}` : '');
      dlgOpen = false;
      selected = new Map();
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

<h1>Конвертация</h1>
<p class="muted intro">
  Выберите в медиатеке сырые аудио/видеофайлы (видно всё, включая не попавшее в каталог) и укажите, куда и
  как их сконвертировать. Видео — в H.264+AAC MP4 (играет везде); аудио — во FLAC/MP3/AAC. Один видеофайл —
  детальный выбор дорожек; пачка — авто-правила по приоритету языков.
</p>
{#if error}<p class="err">{error}</p>{/if}
{#if notice}<p class="notice">{notice}</p>{/if}

<div class="panes">
  <!-- ── ЛЕВАЯ ПАНЕЛЬ: ИСТОЧНИК ─────────────────────────────── -->
  <section class="pane">
    <h2>Источник</h2>
    <div class="fsbar">
      {#each fs.roots as r (r.path)}
        <button
          class="rootbtn"
          class:on={fs.path === r.path || fs.path.startsWith(r.path + '/')}
          on:click={() => nav(r.path)}
        >
          <Icon name={r.name === 'audio' ? 'music' : 'film'} size={14} />
          {r.name}
        </button>
      {/each}
      {#if crumbs.length}
        <span class="crumbs">
          {#each crumbs as c, i (c.path)}
            {#if i > 0}<span class="sep">/</span>{/if}
            <button class="crumb" on:click={() => nav(c.path)}>{c.name}</button>
          {/each}
        </span>
      {/if}
    </div>

    {#if fs.path}
      <div class="fslist">
        {#if fs.parent && fs.parent !== fs.path}
          <button class="fsrow updir" on:click={() => nav(fs.parent ?? '')}>
            <Icon name="folder" size={16} /> ..
          </button>
        {/if}
        {#if dirMediaFiles.length}
          <label class="fsrow selall">
            <input type="checkbox" checked={allDirSelected} on:change={toggleSelectAllDir} />
            <Icon name="check" size={16} />
            <span class="fname">Выбрать все медиафайлы в папке ({dirMediaFiles.length})</span>
          </label>
        {/if}
        {#each fs.dirs as d (d.path)}
          <button class="fsrow dir" on:click={() => nav(d.path)}>
            <Icon name="folder" size={16} />
            <span class="fname">{d.name}</span>
            <Icon name="chevron-right" size={14} />
          </button>
        {/each}
        {#each fs.files as f (f.path)}
          <label class="fsrow file" class:dim={!f.media} class:sel={selected.has(f.path)}>
            <input type="checkbox" disabled={!f.media} checked={selected.has(f.path)} on:change={() => toggle(f)} />
            <span class="ext" class:done={['mp4', 'flac', 'mp3', 'm4a'].includes(f.ext ?? '')}>{f.ext || '?'}</span>
            <span class="fname">{f.name}</span>
            <span class="fsize muted">{fmtBytes(f.size ?? 0)}</span>
          </label>
        {/each}
        {#if !fs.dirs.length && !fs.files.length}
          <p class="muted">Папка пуста.</p>
        {/if}
      </div>
    {:else}
      <p class="muted">Выберите корень медиатеки выше.</p>
    {/if}
  </section>

  <!-- ── ПРАВАЯ ПАНЕЛЬ: НАЗНАЧЕНИЕ ──────────────────────────── -->
  <section class="pane dest">
    <h2>Назначение</h2>
    <div class="fsbar">
      {#each dstFs.roots as r (r.path)}
        <button
          class="rootbtn"
          class:on={dstFs.path === r.path || dstFs.path.startsWith(r.path + '/')}
          on:click={() => dstNav(r.path)}
        >
          <Icon name={r.name === 'audio' ? 'music' : 'film'} size={14} />
          {r.name}
        </button>
      {/each}
      {#if dstCrumbs.length}
        <span class="crumbs">
          {#each dstCrumbs as c, i (c.path)}
            {#if i > 0}<span class="sep">/</span>{/if}
            <button class="crumb" on:click={() => dstNav(c.path)}>{c.name}</button>
          {/each}
        </span>
      {/if}
    </div>

    {#if dstFs.path}
      <div class="fslist">
        {#if dstFs.parent && dstFs.parent !== dstFs.path}
          <button class="fsrow updir" on:click={() => dstNav(dstFs.parent ?? '')}>
            <Icon name="folder" size={16} /> ..
          </button>
        {/if}
        {#each dstFs.dirs as d (d.path)}
          <button class="fsrow dir" on:click={() => dstNav(d.path)}>
            <Icon name="folder" size={16} />
            <span class="fname">{d.name}</span>
            <Icon name="chevron-right" size={14} />
          </button>
        {/each}
        {#if !dstFs.dirs.length}
          <p class="muted small">Вложенных папок нет — можно создать новую ниже.</p>
        {/if}
      </div>
      <div class="mkdir">
        <input
          bind:value={newDirName}
          placeholder="Имя новой папки"
          on:keydown={(e) => e.key === 'Enter' && (e.preventDefault(), createDir())}
        />
        <button class="usecur" disabled={!newDirName.trim() || !dstFs.path || dstBusy} on:click={createDir}>
          <Icon name="folder" size={13} /> Создать
        </button>
      </div>
      <div class="destnote">Сюда: <code>{dstDir}</code></div>
    {:else}
      <p class="muted">Выберите корень для папки назначения.</p>
    {/if}
  </section>
</div>

{#if selArr.length}
  <div class="selbar">
    <span>
      Выбрано: <b>{selArr.length}</b> · {fmtBytes(selBytes)}
      {#if selVideo.length && selAudio.length}(видео {selVideo.length}, аудио {selAudio.length}){/if}
    </span>
    <button class="primary" on:click={openDialog}>Параметры и в очередь…</button>
    <button on:click={() => (selected = new Map())}>Снять выбор</button>
  </div>
{/if}

{#if dlgOpen}
  <div class="scrim" role="presentation" on:click={(e) => e.target === e.currentTarget && (dlgOpen = false)}>
    <div class="dlg" role="dialog" aria-label="Параметры конвертации">
      <h3>{detailed ? selArr[0]?.name : `Пакет: ${selArr.length} файлов`}</h3>

      {#if detailed}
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
            <p class="note">
              Дорожка по умолчанию ({defStream?.codec}) не играет в браузере как есть — будет перекодирована в
              AAC. Остальные копируются без потерь.
            </p>
          {/if}
          <h4>Субтитры</h4>
          {#if subStreams.length}
            {#each subSel as sel (sel.index)}
              {@const s = subStreams.find((st) => st.index === sel.index)}
              {#if s}
                <label class="subrow"><input type="checkbox" bind:checked={sel.on} /> {streamLabel(s)}</label>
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
        {/if}
      {:else}
        {#if selVideo.length}
          <h4>Видео ({selVideo.length})</h4>
          <p class="muted small">
            Авто-правила: все аудиодорожки копируются, по умолчанию — первая по приоритету языков
            (несовместимая с браузером — в AAC), все текстовые субтитры переносятся.
          </p>
          <label class="field">Приоритет языков <input bind:value={langPriority} placeholder="rus,eng" /></label>
        {/if}
        {#if selAudio.length}
          <h4>Аудио ({selAudio.length})</h4>
          <label class="field">
            Целевой формат
            <select bind:value={audioTarget}>
              <option value="flac">FLAC — без потерь</option>
              <option value="mp3">MP3 320 кбит/с</option>
              <option value="m4a">AAC 256 кбит/с (m4a)</option>
            </select>
          </label>
        {/if}
      {/if}

      {#if detailed || selVideo.length}
        <h4>Кодирование видео</h4>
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
        </div>
      {/if}

      <h4>Куда</h4>
      <label class="dstrow"><input type="radio" bind:group={dstMode} value="inplace" /> рядом с исходником (замена)</label>
      <label class="dstrow">
        <input type="radio" bind:group={dstMode} value="dir" disabled={!dstDir} />
        в папку «Назначение»: <code>{dstDir || 'не выбрана (правая панель)'}</code>
      </label>
      {#if dstMode === 'dir'}
        <p class="muted small">Папку можно сменить в правой панели «Назначение» — там же «Создать папку».</p>
      {/if}
      <label class="keep"><input type="checkbox" bind:checked={keepOriginal} /> сохранить оригинал</label>

      <div class="dlgfoot">
        <button
          class="primary"
          disabled={queueing ||
            (detailed && !audioSel.some((a) => a.on)) ||
            (dstMode === 'dir' && !dstDir)}
          on:click={enqueue}
        >
          В очередь{#if !detailed}&nbsp;({selArr.length}){/if}
        </button>
        <button on:click={() => (dlgOpen = false)}>Отмена</button>
      </div>
    </div>
  </div>
{/if}

<!-- Очередь — ПОСЛЕ основного управления (источник, назначение, параметры):
     список заданий растёт и не должен отодвигать элементы управления. -->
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
          <button class="loglink" on:click={() => (expandedLog = expandedLog === j.id ? '' : j.id)}>
            {expandedLog === j.id ? 'скрыть лог' : 'показать лог'}
          </button>
          {#if expandedLog === j.id}<pre class="log">{j.error}{'\n'}{j.log_tail}</pre>{/if}
        {/if}
      </div>
    {/each}
  </div>
{/if}

<style>
  .intro {
    max-width: 780px;
    font-size: 0.9rem;
  }
  .notice {
    color: var(--success);
    font-size: 0.9rem;
  }
  /* ── очередь ── */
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
  /* ── браузер файлов ── */
  .fsbar {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
    margin-bottom: 0.5rem;
  }
  .rootbtn {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    border-radius: var(--radius-pill);
  }
  .rootbtn.on {
    border-color: var(--accent);
    color: var(--accent);
  }
  .crumbs {
    display: inline-flex;
    align-items: center;
    gap: 0.15rem;
    flex-wrap: wrap;
    font-size: 0.9rem;
  }
  .crumb {
    border: none;
    background: none;
    padding: 0.1rem 0.25rem;
    color: var(--text-secondary);
  }
  .crumb:hover {
    color: var(--accent);
  }
  .sep {
    color: var(--text-secondary);
  }
  /* ── две панели (source | dest), как в файловом менеджере ── */
  .panes {
    display: flex;
    gap: 1rem;
    align-items: flex-start;
    margin-bottom: 4.5rem; /* место под плавающий selbar */
  }
  .pane {
    flex: 1 1 0;
    min-width: 0;
  }
  .pane.dest {
    border-left: 1px solid var(--border);
    padding-left: 1rem;
  }
  @media (max-width: 760px) {
    .panes {
      flex-direction: column;
    }
    .pane.dest {
      border-left: none;
      border-top: 1px solid var(--border);
      padding-left: 0;
      padding-top: 0.6rem;
    }
  }
  .fslist {
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: 58vh;
    overflow-y: auto;
  }
  .destnote {
    font-size: 0.85rem;
    margin-top: 0.6rem;
    word-break: break-all;
  }
  .destnote code {
    color: var(--accent);
  }
  .fsrow {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    padding: 0.38rem 0.6rem;
    border: 1px solid transparent;
    border-radius: var(--radius-sm);
    background: none;
    text-align: left;
    font: inherit;
    color: var(--text-primary);
  }
  .fsrow.dir,
  .fsrow.updir {
    cursor: pointer;
  }
  .fsrow.dir:hover,
  .fsrow.updir:hover {
    background: var(--bg-secondary);
  }
  .fsrow.file {
    cursor: pointer;
  }
  .fsrow.file.dim {
    opacity: 0.45;
    cursor: default;
  }
  .fsrow.file.sel {
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent) 8%, transparent);
  }
  .fname {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .fsize {
    flex: 0 0 auto;
    font-size: 0.85rem;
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
  .ext.done {
    background: var(--bg-secondary);
    color: var(--text-secondary);
  }
  .selbar {
    position: fixed;
    left: 50%;
    bottom: calc(var(--player-height) + 1rem);
    transform: translateX(-50%);
    z-index: var(--z-toast);
    display: flex;
    align-items: center;
    gap: 0.8rem;
    padding: 0.55rem 1rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: var(--radius-pill);
    box-shadow: var(--shadow-2);
    max-width: 94vw;
    flex-wrap: wrap;
  }
  /* ── диалог ── */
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
  .small {
    font-size: 0.82rem;
    margin: 0.2rem 0 0.5rem;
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
  .field {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.9rem;
    margin: 0.3rem 0;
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
  .dstrow {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.9rem;
    margin: 0.25rem 0;
    flex-wrap: wrap;
  }
  .dstpath {
    flex: 1;
    min-width: 200px;
  }
  .usecur {
    font-size: 0.8rem;
    padding: 0.25rem 0.6rem;
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
  }
  .fsrow.selall {
    cursor: pointer;
    color: var(--accent);
    font-weight: 600;
  }
  .fsrow.selall:hover {
    background: var(--bg-secondary);
  }
  .mkdir {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }
  .mkdir input {
    flex: 1;
    min-width: 0;
  }
  .keep {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    font-size: 0.9rem;
    margin-top: 0.6rem;
  }
  .dlgfoot {
    display: flex;
    gap: 0.6rem;
    justify-content: flex-end;
    margin-top: 1rem;
  }
</style>
