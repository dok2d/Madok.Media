<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { engine } from '../audio/engine';
  import type { Track } from '../api/types';
  import Icon from '../lib/Icon.svelte';
  import Crumbs from '../lib/Crumbs.svelte';
  import Pager from '../lib/Pager.svelte';
  import { alertModal } from '../lib/modal';

  interface UT {
    id: string;
    path: string;
    title: string;
    artist?: string | null;
    album?: string | null;
    genre?: string | null;
    year?: number | null;
    saving?: boolean;
    saved?: boolean;
  }

  const LIMIT = 50;
  let tracks: UT[] = [];
  let total = 0;
  let page = 0;
  let q = '';
  let error = '';
  let loading = true;
  let reqSeq = 0;
  let debounce: ReturnType<typeof setTimeout>;

  async function load() {
    const my = ++reqSeq;
    loading = true;
    try {
      const res = await api.get<{ data: UT[]; total: number }>('/admin/unidentified', {
        limit: LIMIT,
        offset: page * LIMIT,
        q,
      });
      if (my !== reqSeq) return;
      tracks = res.data ?? [];
      total = res.total ?? 0;
    } catch (e) {
      if (my === reqSeq) error = (e as Error).message;
    } finally {
      if (my === reqSeq) loading = false;
    }
  }
  function onSearch() {
    clearTimeout(debounce);
    debounce = setTimeout(() => {
      page = 0;
      load();
    }, 300);
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }

  async function save(t: UT) {
    t.saving = true;
    tracks = tracks;
    try {
      await api.patch(`/admin/tracks/${t.id}`, {
        title: t.title,
        artist: t.artist ?? '',
        album: t.album ?? '',
        genre: t.genre ?? '',
        year: t.year ?? 0,
      });
      t.saved = true; // row stays visible (marked done) — no full-page reload
      total = Math.max(0, total - 1);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      t.saving = false;
      tracks = tracks;
    }
  }

  // Guess artist/title from the file name: "11. Artist - Title.mp3" and friends.
  function guessFromName(t: UT): void {
    const base = (t.path.split('/').pop() ?? '').replace(/\.[^.]+$/, '');
    let rest = base.replace(/^\d{1,3}[.\-_ ]+\s*/, ''); // strip a leading track number
    const dash = rest.split(/\s+-\s+/);
    if (dash.length >= 2) {
      if (!t.artist) t.artist = dash[0].trim();
      if (!t.title || t.title === base) t.title = dash.slice(1).join(' - ').trim();
    } else if (!t.title || t.title === base) {
      t.title = rest.trim();
    }
    // The parent folder is very often the album (or the artist's album dir).
    const parent = t.path.split('/').slice(-2, -1)[0] ?? '';
    if (!t.album && parent) t.album = parent.replace(/^\d{4}\s*[-–]\s*/, '');
    const ym = parent.match(/^(19|20)\d{2}/);
    if (!t.year && ym) t.year = Number(ym[0]);
    tracks = tracks;
  }
  function guessAll() {
    for (const t of tracks) if (!t.saved) guessFromName(t);
  }

  function preview(t: UT) {
    void engine.playQueue(
      [{ id: t.id, title: t.title || t.path.split('/').pop(), artist_name: t.artist ?? '' } as Track],
      0,
    );
  }

  function baseName(p: string): string {
    return p.split('/').pop() ?? p;
  }
  function dirName(p: string): string {
    return p.split('/').slice(0, -1).join('/');
  }

  // Automatic recognition (MusicBrainz) runs through the shared job queue.
  let enriching = false;
  async function runEnrich() {
    enriching = true;
    try {
      await api.post('/admin/jobs', { kind: 'enrich' });
      await alertModal(
        'Распознавание поставлено в очередь (батч до 50 треков за проход). Статус — в «Сканер → Процессы»; страница обновится после завершения.',
      );
    } catch (e) {
      await alertModal('Не удалось запустить: ' + (e as Error).message);
    } finally {
      enriching = false;
    }
  }

  onMount(load);
</script>

<Crumbs items={[{ title: 'Админка', href: '#/admin' }]} current="Нераспознанные" />
<div class="head">
  <h1>Не опознанные треки {#if total}<span class="count">{total}</span>{/if}</h1>
  <div class="tools">
    <input type="search" placeholder="Поиск по пути или названию" bind:value={q} on:input={onSearch} />
    <button on:click={guessAll} disabled={!tracks.length} title="Заполнить пустые поля из имён файлов и папок">
      <Icon name="sparkles" size={14} /> Из имён файлов
    </button>
    <button on:click={runEnrich} disabled={enriching} title="Поискать метаданные в MusicBrainz (фоновая задача)">
      <Icon name="search" size={14} /> Распознать автоматически
    </button>
  </div>
</div>
<p class="muted subtitle">
  Треки с неполными метаданными: без исполнителя, без альбома или с плейсхолдерами «(Unknown …)».
  Прослушайте (▶), заполните поля — вручную, «из имён файлов» или автоматическим распознаванием — и
  сохраните: правки попадут в базу и в теги файла.
</p>
{#if error}<p class="err">{error}</p>{/if}

{#if loading && !tracks.length}
  <div class="skeletons">{#each Array(8) as _, i (i)}<div class="skeleton row"></div>{/each}</div>
{:else if tracks.length === 0}
  <p class="muted empty">{q ? 'Ничего не найдено.' : 'Все треки опознаны.'}</p>
{:else}
  <div class="table-wrap" class:dim={loading}>
    <table>
      <thead>
        <tr>
          <th></th>
          <th>Файл</th>
          <th>Название</th>
          <th>Исполнитель</th>
          <th>Альбом</th>
          <th>Жанр</th>
          <th>Год</th>
          <th></th>
        </tr>
      </thead>
      <tbody>
        {#each tracks as t (t.id)}
          <tr class:done={t.saved}>
            <td class="act">
              <button class="icon" title="Прослушать" on:click={() => preview(t)}>
                <Icon name="play" size={14} />
              </button>
            </td>
            <td class="file" title={t.path}>
              <span class="fname">{baseName(t.path)}</span>
              <span class="fdir muted">{dirName(t.path)}</span>
            </td>
            <td><input bind:value={t.title} disabled={t.saved} /></td>
            <td><input bind:value={t.artist} disabled={t.saved} /></td>
            <td><input bind:value={t.album} disabled={t.saved} /></td>
            <td class="genre"><input bind:value={t.genre} disabled={t.saved} /></td>
            <td><input class="year nospin" type="number" inputmode="numeric" bind:value={t.year} disabled={t.saved} /></td>
            <td class="act save">
              {#if t.saved}
                <span class="okmark" title="Сохранено"><Icon name="check" size={16} /></span>
              {:else}
                <button class="icon" title="Подставить из имени файла" on:click={() => guessFromName(t)}>
                  <Icon name="sparkles" size={14} />
                </button>
                <button class="primary" on:click={() => save(t)} disabled={t.saving}>
                  {t.saving ? '…' : 'Сохранить'}
                </button>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  <Pager {page} limit={LIMIT} {total} on:page={onPage} />
{/if}

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
  .head h1 {
    margin-bottom: var(--space-1);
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
    align-items: center;
    flex-wrap: wrap;
  }
  .tools input[type='search'] {
    min-width: 14rem;
  }
  .tools button {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
  .subtitle {
    margin: 0 0 var(--space-4);
    font-size: var(--fs-sm);
    max-width: 720px;
  }
  .table-wrap {
    overflow-x: auto;
  }
  .table-wrap.dim {
    opacity: 0.55;
    pointer-events: none;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    padding: 0.4rem 0.45rem;
    border-bottom: 1px solid var(--border);
    text-align: left;
    vertical-align: middle;
  }
  thead th {
    color: var(--text-secondary);
    font-size: var(--fs-xs);
    font-weight: var(--weight-semibold);
    text-transform: uppercase;
    letter-spacing: 0.04em;
    white-space: nowrap;
  }
  tbody tr:hover {
    background: var(--bg-secondary);
  }
  tr.done {
    opacity: 0.55;
  }
  .file {
    max-width: 220px;
  }
  .fname {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-sm);
  }
  .fdir {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-xs);
    direction: rtl; /* ellipsis on the LEFT — the tail of the path matters more */
    text-align: left;
  }
  td input:not([type='number']) {
    width: 100%;
    min-width: 7rem;
  }
  td .year {
    width: 5rem;
  }
  .genre input {
    min-width: 5.5rem;
  }
  .act {
    white-space: nowrap;
  }
  .act.save {
    text-align: right;
  }
  .icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0.3rem;
    min-width: 30px;
    min-height: 30px;
    border-radius: var(--radius-pill);
    background: none;
  }
  .okmark {
    color: var(--success);
    display: inline-flex;
  }
  .empty {
    text-align: center;
    padding: var(--space-6) 0;
  }
  .skeletons {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }
  .skeleton.row {
    height: 44px;
    border-radius: var(--radius-sm);
  }
</style>
