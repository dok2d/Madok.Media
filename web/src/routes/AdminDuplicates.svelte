<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { confirmModal, alertModal } from '../lib/modal';
  import Crumbs from '../lib/Crumbs.svelte';
  import Icon from '../lib/Icon.svelte';
  import Pager from '../lib/Pager.svelte';
  import { engine } from '../audio/engine';
  import type { Track } from '../api/types';

  interface DupTrack {
    id: string;
    path: string;
    title: string;
    artist?: string | null;
    bitrate?: number | null;
    size_bytes: number;
  }
  interface DupGroup {
    hash: string;
    tracks: DupTrack[];
  }
  interface DupVideo {
    id: string;
    path: string;
    title: string;
    size_bytes: number;
  }
  interface DupVideoGroup {
    hash: string;
    items: DupVideo[];
  }

  // The list is paged and the header numbers come from the server: with tens
  // of thousands of duplicate groups a full listing froze the page (and the
  // JSON alone was tens of megabytes).
  const LIMIT = 50;
  let groups: DupGroup[] = [];
  let page = 0;
  let totalGroups = 0;
  let extraTracks = 0;
  let extraBytes = 0;
  let vgroups: DupVideoGroup[] = [];
  let vpage = 0;
  let vTotalGroups = 0;
  let vExtraItems = 0;
  let vExtraBytes = 0;
  let loading = true;
  let error = '';
  let cleaning = false;

  async function load() {
    loading = true;
    try {
      const r = await api.get<{
        data: DupGroup[];
        total_groups: number;
        extra_tracks: number;
        extra_bytes: number;
        video_data: DupVideoGroup[];
        video_total_groups: number;
        video_extra_items: number;
        video_extra_bytes: number;
      }>('/admin/duplicates', { limit: LIMIT, offset: page * LIMIT, voffset: vpage * LIMIT });
      groups = r.data ?? [];
      totalGroups = r.total_groups ?? 0;
      extraTracks = r.extra_tracks ?? 0;
      extraBytes = r.extra_bytes ?? 0;
      vgroups = r.video_data ?? [];
      vTotalGroups = r.video_total_groups ?? 0;
      vExtraItems = r.video_extra_items ?? 0;
      vExtraBytes = r.video_extra_bytes ?? 0;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }
  function onVPage(e: CustomEvent<number>) {
    vpage = e.detail;
    load();
  }

  async function cleanupVideoGroup(g: DupVideoGroup, delFiles: boolean) {
    const n = g.items.length - 1;
    const msg = delFiles
      ? `Оставить «${baseName(g.items[0].path)}», остальные ${n} УДАЛИТЬ С ДИСКА и скрыть из базы? Файлы будут удалены безвозвратно.`
      : `Оставить «${baseName(g.items[0].path)}» и скрыть остальные ${n} из базы? История просмотра и «смотреть позже» переедут на оставшуюся копию, файлы на диске останутся.`;
    if (!(await confirmModal(msg, { ok: delFiles ? 'Удалить с диска' : 'Вычистить', danger: delFiles }))) return;
    try {
      const r = await api.post<{ files_deleted: number; files_failed: number; files_error: string }>(
        '/admin/duplicates/cleanup',
        { video_hashes: [g.hash], delete_files: delFiles },
      );
      if (delFiles && r.files_failed > 0)
        await alertModal(
          `Скрыто из базы, но ${r.files_failed} файл(ов) удалить не удалось: ${r.files_error}. ` +
            'Если это read-only — медиа смонтировано без записи (MEDIA_*_MODE=rw в .env).',
        );
      await load();
    } catch (e) {
      await alertModal('Ошибка: ' + (e as Error).message);
    }
  }

  function fmtSize(n: number): string {
    if (n >= 1 << 30) return (n / (1 << 30)).toFixed(1) + ' ГБ';
    if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + ' МБ';
    return (n / (1 << 10)).toFixed(0) + ' КБ';
  }

  // Bulk cleanup runs through the shared maintenance queue: it can be long on
  // big libraries, gets a status row in «Обслуживание → Процессы», per-job
  // cancellation, and never races a scan.
  async function cleanupAll() {
    if (
      !(await confirmModal(
        `Вычистить все дубли (аудио: ${extraTracks}, видео: ${vExtraItems}) — лишние записи будут скрыты из базы (мягкое удаление, файлы на диске не трогаются). ` +
          'В каждой группе останется лучшая копия; лайки, плейлисты и история просмотра переедут на неё.',
        { ok: 'В очередь', danger: true },
      ))
    )
      return;
    cleaning = true;
    try {
      await api.post('/admin/jobs', { kind: 'dedupe' });
      await alertModal('Поставлено в очередь. Статус и итог — в «Обслуживание → Процессы»; список здесь обновится после завершения.');
    } catch (e) {
      await alertModal('Ошибка: ' + (e as Error).message);
    } finally {
      cleaning = false;
    }
  }

  async function cleanupGroup(g: DupGroup, delFiles: boolean) {
    const n = g.tracks.length - 1;
    const msg = delFiles
      ? `Оставить «${baseName(g.tracks[0].path)}», остальные ${n} УДАЛИТЬ С ДИСКА и скрыть из базы? Файлы будут удалены безвозвратно.`
      : `Оставить «${baseName(g.tracks[0].path)}» и скрыть остальные ${n} из базы? Файлы на диске останутся.`;
    if (!(await confirmModal(msg, { ok: delFiles ? 'Удалить с диска' : 'Вычистить', danger: delFiles }))) return;
    try {
      const r = await api.post<{ files_deleted: number; files_failed: number; files_error: string }>(
        '/admin/duplicates/cleanup',
        { hashes: [g.hash], delete_files: delFiles },
      );
      if (delFiles && r.files_failed > 0)
        await alertModal(
          `Скрыто из базы, но ${r.files_failed} файл(ов) удалить не удалось: ${r.files_error}. ` +
            'Если это read-only — медиа смонтировано без записи (MEDIA_*_MODE=rw в .env).',
        );
      await load(); // totals changed too — refresh the page slice
    } catch (e) {
      await alertModal('Ошибка: ' + (e as Error).message);
    }
  }

  function preview(t: DupTrack) {
    void engine.playQueue([{ id: t.id, title: t.title, artist_name: t.artist ?? '' } as Track], 0);
  }
  function dirName(p: string): string {
    return p.split('/').slice(0, -1).join('/');
  }
  function baseName(p: string): string {
    return p.split('/').pop() ?? p;
  }

  onMount(load);
</script>

<Crumbs items={[{ title: 'Админка', href: '#/admin' }]} current="Дубликаты" />
<div class="head">
  <h1>Дубликаты аудио {#if totalGroups}<span class="count">{totalGroups} групп</span>{/if}</h1>
  {#if totalGroups}
    <button class="primary" on:click={cleanupAll} disabled={cleaning}>
      {cleaning ? 'Вычистка…' : `Вычистить все (${extraTracks}, ${fmtSize(extraBytes)})`}
    </button>
  {/if}
</div>
<p class="muted subtitle">
  Побайтово одинаковые треки (по хешу содержимого) в разных папках. Вычистка скрывает лишние записи из
  базы — файлы на диске не удаляются; в группе остаётся копия с лучшим битрейтом, лайки и вхождения в
  плейлисты переезжают на неё.
</p>
{#if error}<p class="err">{error}</p>{/if}

{#if loading}
  <div class="skels">{#each Array(5) as _, i (i)}<div class="skeleton row"></div>{/each}</div>
{:else if !totalGroups}
  <p class="muted empty">Дубликатов не найдено — каталог чист.</p>
{:else}
  {#each groups as g (g.hash)}
    <div class="group card">
      <div class="ghead">
        <span class="gtitle">{g.tracks[0].title}{#if g.tracks[0].artist} — {g.tracks[0].artist}{/if}</span>
        <span class="gacts">
          <button class="link" on:click={() => cleanupGroup(g, false)}>Удалить дубли из базы</button>
          <button class="link danger" on:click={() => cleanupGroup(g, true)}>Удалить с диска и из базы</button>
        </span>
      </div>
      <table>
        <tbody>
          {#each g.tracks as t, i (t.id)}
            <tr class:keeper={i === 0}>
              <td class="act">
                <button class="icon" title="Прослушать" on:click={() => preview(t)}>
                  <Icon name="play" size={13} />
                </button>
              </td>
              <td class="file" title={t.path}>
                <span class="fname">{baseName(t.path)}</span>
                <span class="fdir muted">{dirName(t.path)}</span>
              </td>
              <td class="muted nowrap">{t.bitrate ? t.bitrate + ' kbps' : '—'}</td>
              <td class="muted nowrap">{fmtSize(t.size_bytes)}</td>
              <td class="nowrap">
                {#if i === 0}<span class="pill keep">останется</span>
                {:else}<span class="pill drop">будет скрыт</span>{/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/each}
  <Pager {page} limit={LIMIT} total={totalGroups} on:page={onPage} />
{/if}

<div class="head vhead">
  <h1>Дубликаты видео {#if vTotalGroups}<span class="count">{vTotalGroups} групп</span>{/if}</h1>
</div>
<p class="muted subtitle">
  Побайтово одинаковые видеофайлы (хеш + размер) в разных папках. В группе остаётся самая ранняя
  копия; отметки «просмотрено», позиции и «смотреть позже» переезжают на неё.
  {#if vExtraItems}Лишних: {vExtraItems} · {fmtSize(vExtraBytes)}.{/if}
</p>
{#if !loading && !vTotalGroups}
  <p class="muted empty">Видео-дубликатов не найдено.</p>
{:else if !loading}
  {#each vgroups as g (g.hash)}
    <div class="group card">
      <div class="ghead">
        <span class="gtitle">{g.items[0].title}</span>
        <span class="gacts">
          <button class="link" on:click={() => cleanupVideoGroup(g, false)}>Удалить дубли из базы</button>
          <button class="link danger" on:click={() => cleanupVideoGroup(g, true)}>Удалить с диска и из базы</button>
        </span>
      </div>
      <table>
        <tbody>
          {#each g.items as v, i (v.id)}
            <tr class:keeper={i === 0}>
              <td class="file" title={v.path}>
                <span class="fname">{baseName(v.path)}</span>
                <span class="fdir muted">{dirName(v.path)}</span>
              </td>
              <td class="muted nowrap">{fmtSize(v.size_bytes)}</td>
              <td class="nowrap">
                {#if i === 0}<span class="pill keep">останется</span>
                {:else}<span class="pill drop">будет скрыт</span>{/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/each}
  <Pager page={vpage} limit={LIMIT} total={vTotalGroups} on:page={onVPage} />
{/if}

<style>
  .gacts {
    display: inline-flex;
    gap: 0.9rem;
    flex: 0 0 auto;
  }
  .link.danger {
    color: var(--danger);
  }
  .vhead {
    margin-top: var(--space-6);
  }
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
  .count {
    font-size: var(--fs-sm);
    font-weight: 400;
    color: var(--text-secondary);
    margin-left: 0.35rem;
  }
  .subtitle {
    margin: 0 0 var(--space-4);
    font-size: var(--fs-sm);
    max-width: 760px;
  }
  .group {
    margin-bottom: var(--space-4);
    background: var(--bg-elevated);
    box-shadow: var(--shadow-1);
  }
  .ghead {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: var(--space-2);
    margin-bottom: var(--space-2);
  }
  .gtitle {
    font-weight: var(--weight-semibold);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .link {
    background: none;
    border: none;
    color: var(--accent);
    flex: 0 0 auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  td {
    padding: 0.35rem 0.45rem;
    border-top: 1px solid var(--border);
    vertical-align: middle;
  }
  tr.keeper {
    background: color-mix(in srgb, var(--success) 7%, transparent);
  }
  .file {
    max-width: 380px;
  }
  .fname {
    display: block;
    font-size: var(--fs-sm);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .fdir {
    display: block;
    font-size: var(--fs-xs);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
  }
  .nowrap {
    white-space: nowrap;
    font-size: var(--fs-sm);
  }
  .pill {
    font-size: var(--fs-xs);
    padding: 0.1rem 0.5rem;
    border-radius: var(--radius-pill);
  }
  .pill.keep {
    background: color-mix(in srgb, var(--success) 15%, transparent);
    color: var(--success);
  }
  .pill.drop {
    background: var(--bg-secondary);
    color: var(--text-secondary);
  }
  .icon {
    display: inline-flex;
    padding: 0.25rem;
    min-width: 28px;
    min-height: 28px;
    border-radius: var(--radius-pill);
    background: none;
  }
  .empty {
    text-align: center;
    padding: var(--space-6) 0;
  }
  .skels {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  .skeleton.row {
    height: 90px;
  }
</style>
