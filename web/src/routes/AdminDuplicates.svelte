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

  // The list is paged and the header numbers come from the server: with tens
  // of thousands of duplicate groups a full listing froze the page (and the
  // JSON alone was tens of megabytes).
  const LIMIT = 50;
  let groups: DupGroup[] = [];
  let page = 0;
  let totalGroups = 0;
  let extraTracks = 0;
  let extraBytes = 0;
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
      }>('/admin/duplicates', { limit: LIMIT, offset: page * LIMIT });
      groups = r.data ?? [];
      totalGroups = r.total_groups ?? 0;
      extraTracks = r.extra_tracks ?? 0;
      extraBytes = r.extra_bytes ?? 0;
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
        `Вычистить все дубли: ${extraTracks} лишних записей будут скрыты из базы (мягкое удаление, файлы на диске не трогаются). ` +
          'В каждой группе останется копия с лучшим битрейтом; лайки и плейлисты переедут на неё.',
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

  async function cleanupGroup(g: DupGroup) {
    if (
      !(await confirmModal(
        `Оставить «${g.tracks[0].path.split('/').pop()}» и скрыть остальные ${g.tracks.length - 1}?`,
        { ok: 'Вычистить' },
      ))
    )
      return;
    try {
      await api.post('/admin/duplicates/cleanup', { hashes: [g.hash] });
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
  <h1>Дубликаты файлов {#if totalGroups}<span class="count">{totalGroups} групп</span>{/if}</h1>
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
        <button class="link" on:click={() => cleanupGroup(g)}>Вычистить группу</button>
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

<style>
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
