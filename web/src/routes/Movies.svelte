<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { totalKeeper } from '../lib/pagedList';
  import type { ListResponse, Movie } from '../api/types';
  import Pager from '../lib/Pager.svelte';
  import VideoCard from '../lib/VideoCard.svelte';
  import Icon from '../lib/Icon.svelte';
  import { user } from '../stores/auth';
  import { alertModal } from '../lib/modal';

  const LIMIT = 60;
  let movies: Movie[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  let loading = true;
  let q = '';
  let sort: 'title' | 'year' | 'recently_added' = 'title';
  const tk = totalKeeper();
  $: isAdmin = $user?.role === 'admin';

  // Franchises render as folder cards at the top of the grid (page 0, no
  // search); their member movies are folded out of the flat list server-side.
  interface Franchise {
    id: string;
    title: string;
    count: number;
    cover_id?: string;
  }
  let franchises: Franchise[] = [];
  async function loadFranchises() {
    try {
      franchises = (await api.get<{ data: Franchise[] }>('/video/franchises')).data ?? [];
    } catch {
      franchises = [];
    }
  }

  // Admin grouping mode: tick movies, name the franchise, done.
  let grouping = false;
  let picked = new Set<string>();
  let groupName = '';
  let groupBusy = false;
  function togglePick(id: string) {
    if (picked.has(id)) picked.delete(id);
    else picked.add(id);
    picked = picked;
  }
  async function createFranchise() {
    const name = groupName.trim();
    if (!name || picked.size === 0 || groupBusy) return;
    groupBusy = true;
    try {
      await api.post('/admin/franchises', { title: name, movie_ids: [...picked] });
      grouping = false;
      picked = new Set();
      groupName = '';
      await Promise.all([load(), loadFranchises()]);
    } catch (e) {
      await alertModal('Ошибка: ' + (e as Error).message);
    } finally {
      groupBusy = false;
    }
  }

  let reqSeq = 0;
  async function load() {
    const my = ++reqSeq;
    loading = true;
    try {
      const res = await api.get<ListResponse<Movie>>('/movies', {
        limit: LIMIT,
        offset: page * LIMIT,
        q,
        sort,
        order: sort === 'recently_added' ? 'desc' : 'asc',
        ...tk.countParam('movies:' + q + ':' + sort),
      });
      if (my !== reqSeq) return;
      movies = res.data ?? [];
      total = tk.absorb('movies:' + q + ':' + sort, res.total);
    } catch (e) {
      if (my === reqSeq) error = (e as Error).message;
    } finally {
      if (my === reqSeq) loading = false;
    }
  }
  let debounce: ReturnType<typeof setTimeout>;
  function onSearch() {
    clearTimeout(debounce);
    debounce = setTimeout(() => {
      page = 0;
      load();
    }, 300);
  }
  function onSort() {
    page = 0;
    load();
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }
  onMount(() => {
    void load();
    void loadFranchises();
  });
</script>

<div class="head">
  <h1>Фильмы {#if total > 0}<span class="count">{total}</span>{/if}</h1>
  <div class="tools">
    <input type="search" placeholder="Поиск по названию" bind:value={q} on:input={onSearch} />
    <select bind:value={sort} on:change={onSort} aria-label="Сортировка">
      <option value="title">По названию</option>
      <option value="year">По году</option>
      <option value="recently_added">Сначала новые</option>
    </select>
    {#if isAdmin}
      <button class:on={grouping} on:click={() => { grouping = !grouping; picked = new Set(); }}>
        {grouping ? 'Отменить' : 'Группировать'}
      </button>
    {/if}
  </div>
</div>
{#if grouping}
  <div class="groupbar card">
    <span class="muted">Отметьте фильмы одной франшизы ({picked.size})</span>
    <input placeholder="Название франшизы" bind:value={groupName} />
    <button class="primary" on:click={createFranchise} disabled={!groupName.trim() || !picked.size || groupBusy}>
      {groupBusy ? 'Сохранение…' : 'Собрать во франшизу'}
    </button>
  </div>
{/if}
{#if error}<p class="err">{error}</p>{/if}

{#if loading && !movies.length}
  <div class="grid">
    {#each Array(12) as _, i (i)}<div class="skel"><div class="skeleton thumb"></div><div class="skeleton line"></div></div>{/each}
  </div>
{:else if !movies.length}
  <p class="muted empty">
    {#if q}<Icon name="search" size={18} /> По запросу «{q}» ничего не найдено.{:else}Фильмов пока нет.{/if}
  </p>
{:else}
  <div class="grid" class:dim={loading}>
    {#if !q && page === 0 && !grouping}
      {#each franchises as f (f.id)}
        <a class="fr" href={'#/video/franchises/' + f.id}>
          <span class="frthumb">
            {#if f.cover_id}
              <img src={`/api/v1/covers/${f.cover_id}?size=512`} alt="" loading="lazy" />
            {/if}
            <span class="frbadge"><Icon name="folder" size={13} /> {f.count}</span>
          </span>
          <span class="frtitle">{f.title}</span>
        </a>
      {/each}
    {/if}
    {#each movies as m (m.id)}
      {#if grouping}
        <div class="pickcell" class:picked={picked.has(m.id)}>
          <VideoCard id={m.id} title={m.title} year={m.year} />
          <button class="pickbtn" aria-pressed={picked.has(m.id)} on:click={() => togglePick(m.id)}>
            {#if picked.has(m.id)}<Icon name="check" size={16} />{/if}
          </button>
        </div>
      {:else}
        <VideoCard id={m.id} title={m.title} year={m.year} />
      {/if}
    {/each}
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
    align-items: center;
    flex-wrap: wrap;
  }
  .tools input[type='search'] {
    min-width: 14rem;
  }
  .err {
    color: var(--danger);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    gap: var(--space-4);
    transition: opacity 0.15s ease;
  }
  .grid.dim {
    opacity: 0.55;
    pointer-events: none;
  }
  .skel .thumb {
    aspect-ratio: 16 / 9;
    border-radius: 6px;
  }
  .skel .line {
    height: 14px;
    margin-top: 0.4rem;
    width: 70%;
    border-radius: var(--radius-xs);
  }
  .empty {
    text-align: center;
    padding: var(--space-6) 0;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: var(--space-2);
  }
  .tools button.on {
    background: var(--accent);
    color: var(--accent-text);
    border-color: var(--accent);
  }
  .groupbar {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    flex-wrap: wrap;
    margin-bottom: var(--space-3);
    padding: var(--space-2) var(--space-3);
  }
  .groupbar input {
    min-width: 16rem;
  }
  /* Franchise folder card */
  .fr {
    color: inherit;
    text-decoration: none;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }
  .frthumb {
    aspect-ratio: 16 / 9;
    border-radius: 6px;
    background: linear-gradient(145deg, color-mix(in srgb, var(--accent) 25%, var(--bg-secondary)), var(--bg-secondary));
    overflow: hidden;
    position: relative;
    display: block;
  }
  .frthumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .frbadge {
    position: absolute;
    top: 0.4rem;
    left: 0.4rem;
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    padding: 0.15rem 0.45rem;
    border-radius: var(--radius-sm);
    background: var(--overlay);
    color: #fff;
    font-size: var(--fs-xs);
  }
  .frtitle {
    font-size: var(--fs-sm);
    font-weight: var(--weight-semibold);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .fr:hover .frtitle {
    color: var(--accent);
  }
  /* Grouping mode */
  .pickcell {
    position: relative;
    border-radius: 8px;
  }
  .pickcell.picked {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .pickbtn {
    position: absolute;
    top: 0.4rem;
    right: 0.4rem;
    width: 28px;
    height: 28px;
    border-radius: var(--radius-pill);
    border: 2px solid #fff;
    background: var(--overlay);
    color: #fff;
    display: grid;
    place-items: center;
    padding: 0;
  }
  .pickcell.picked .pickbtn {
    background: var(--accent);
    border-color: var(--accent);
  }
</style>
