<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { totalKeeper } from '../lib/pagedList';
  import type { ListResponse, Artist } from '../api/types';
  import Pager from '../lib/Pager.svelte';
  import AlphabetBar from '../lib/AlphabetBar.svelte';

  const LIMIT = 60;
  let artists: Artist[] = [];
  let page = 0;
  let total = 0;
  let error = '';
  let loading = true;
  let q = '';
  let letter = '';
  let sort = 'name';
  let debounce: ReturnType<typeof setTimeout>;
  let reqSeq = 0; // out-of-order response guard

  const tk = totalKeeper();
  async function load() {
    const my = ++reqSeq;
    const key = JSON.stringify([sort, q, letter]);
    loading = true;
    try {
      const res = await api.get<ListResponse<Artist>>('/artists', {
        limit: LIMIT,
        offset: page * LIMIT,
        sort,
        q,
        letter,
        ...tk.countParam(key),
      });
      if (my !== reqSeq) return;
      artists = res.data ?? [];
      total = tk.absorb(key, res.total);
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
  function onLetter(e: CustomEvent<string>) {
    letter = e.detail;
    page = 0;
    load();
  }
  function apply() {
    page = 0;
    load();
  }
  function onPage(e: CustomEvent<number>) {
    page = e.detail;
    load();
    window.scrollTo(0, 0);
  }
  function initial(a: Artist): string {
    return (a.name || '?').trim().charAt(0).toUpperCase();
  }
  onMount(load);
</script>

<div class="head">
  <h1>Исполнители {#if total}<span class="count">{total}</span>{/if}</h1>
  <div class="tools">
    <select bind:value={sort} on:change={apply} aria-label="Сортировка">
      <option value="name">По имени</option>
      <option value="recently_added">Недавно добавленные</option>
    </select>
    <input type="search" placeholder="Поиск исполнителя" bind:value={q} on:input={onSearch} />
  </div>
</div>

<AlphabetBar value={letter} on:change={onLetter} />

{#if error}<p class="err">{error}</p>{/if}
{#if loading && !artists.length}
  <div class="grid">
    {#each Array(12) as _, i (i)}<div class="skeleton"></div>{/each}
  </div>
{:else if !artists.length}
  <p class="muted">Ничего не найдено.</p>
{:else}
  <div class="grid">
    {#each artists as a (a.id)}
      <a class="artist" href={'#/music/artists/' + a.id}>
        <span class="face">
          {#if a.has_image}
            <img src={`/api/v1/covers/${a.id}?size=512`} alt="" loading="lazy" />
          {:else if a.cover_album_id}
            <img src={`/api/v1/covers/${a.cover_album_id}?size=512`} alt="" loading="lazy" />
          {:else}
            <span class="letterface">{initial(a)}</span>
          {/if}
        </span>
        <span class="nm" title={a.name}>{a.name}</span>
        <span class="sub">
          {#if a.album_count}{a.album_count} альб. · {/if}{a.track_count ?? 0} тр.
        </span>
      </a>
    {/each}
  </div>
{/if}
<Pager {page} limit={LIMIT} {total} on:page={onPage} />

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .head h1 {
    margin-bottom: var(--space-2);
  }
  .count {
    font-size: var(--fs-sm);
    font-weight: 400;
    color: var(--text-secondary);
    margin-left: 0.35rem;
  }
  .tools {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    flex-wrap: wrap;
  }
  .tools input {
    min-width: 12rem;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(140px, 1fr));
    gap: var(--space-4);
    margin-top: var(--space-3);
  }
  .artist {
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    color: var(--text-primary);
    text-decoration: none;
    min-width: 0;
  }
  .face {
    width: 112px;
    height: 112px;
    border-radius: var(--radius-pill);
    overflow: hidden;
    background: var(--bg-secondary);
    display: grid;
    place-items: center;
    box-shadow: var(--shadow-1);
    transition: box-shadow 0.15s ease, transform 0.15s ease;
  }
  .artist:hover .face {
    box-shadow: var(--shadow-2);
    transform: translateY(-2px);
  }
  .face img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .letterface {
    font-size: var(--fs-2xl);
    font-weight: var(--weight-bold);
    color: var(--text-secondary);
  }
  .nm {
    margin-top: 0.5rem;
    font-weight: var(--weight-semibold);
    max-width: 100%;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .artist:hover .nm {
    color: var(--accent);
  }
  .sub {
    font-size: var(--fs-xs);
    color: var(--text-secondary);
  }
  .skeleton {
    height: 160px;
    border-radius: var(--radius-md);
    background: linear-gradient(100deg, var(--bg-secondary) 40%, var(--bg-elevated) 50%, var(--bg-secondary) 60%);
    background-size: 200% 100%;
    animation: shimmer 1.2s infinite;
  }
  @keyframes shimmer {
    to {
      background-position: -200% 0;
    }
  }
</style>
