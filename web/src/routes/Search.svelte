<script lang="ts">
  import { coverFallback } from '../lib/coverFallback';
  import { querystring, push } from 'svelte-spa-router';
  import { api } from '../api/client';
  import type { Track, Album, Artist, MediaNode } from '../api/types';
  import TrackList from '../lib/TrackList.svelte';
  import AlbumCard from '../lib/AlbumCard.svelte';
  import Icon from '../lib/Icon.svelte';
  import { engine } from '../audio/engine';
  import { nodeHref } from '../lib/medianode';

  interface VideoItemHit {
    id: string;
    title: string;
    year?: number;
    poster_path?: string;
    description?: string;
  }
  interface VideoContainerHit {
    id: string;
    title: string;
    label?: string;
    cover_id?: string;
  }
  interface SectionTrackHit extends Track {
    section_id: string;
    section_name: string;
    group?: string;
  }
  interface Results {
    artists?: Artist[];
    albums?: Album[];
    tracks?: Track[];
    video_items?: VideoItemHit[];
    video_containers?: VideoContainerHit[];
    section_folders?: MediaNode[];
    section_tracks?: SectionTrackHit[];
    // more[группа]=true — результатов больше лимита, есть полная страница
    more?: Record<string, boolean>;
  }
  function sectionHref(h: SectionTrackHit): string {
    return '#/music/sections/' + h.section_id + (h.group ? '?g=' + encodeURIComponent(h.group) : '');
  }

  let q = '';
  let typ = ''; // страница одной группы («показать все»)
  let results: Results = {};
  let error = '';
  let loading = false;

  // Re-run search whenever the query string changes.
  $: {
    const params = new URLSearchParams($querystring);
    const next = params.get('q') ?? '';
    const nextTyp = params.get('type') ?? '';
    if (next !== q || nextTyp !== typ) {
      q = next;
      typ = nextTyp;
      runSearch(q);
    }
  }

  // Группа результатов → значение type для страницы «все результаты».
  const GROUP_TYPE: Record<string, string> = {
    artists: 'artist',
    albums: 'album',
    tracks: 'track',
    section_folders: 'section',
    section_tracks: 'section',
    video_containers: 'video',
    video_items: 'video',
  };
  function allHref(group: string): string {
    return '#/search?q=' + encodeURIComponent(q) + '&type=' + GROUP_TYPE[group];
  }

  let searchSeq = 0; // drop late responses for a superseded query
  async function runSearch(query: string) {
    const my = ++searchSeq;
    error = '';
    results = {};
    if (!query) return;
    loading = true;
    try {
      const params: Record<string, string> = { q: query };
      if (typ) {
        params.type = typ;
        params.limit = '500'; // страница группы — все результаты
      }
      const res = await api.get<Results>('/search', params);
      if (my !== searchSeq) return;
      results = res;
    } catch (e) {
      if (my === searchSeq) error = (e as Error).message;
    } finally {
      if (my === searchSeq) loading = false;
    }
  }

  // Self-sufficient search field (the mobile shell has no search box).
  let input = '';
  let searchEl: HTMLInputElement;
  // Re-tapping the mobile «Поиск» tab (MobileShell) focuses the field.
  import { onMount as __srchOm } from 'svelte';
  __srchOm(() => {
    const focus = () => {
      searchEl?.focus();
      searchEl?.select();
    };
    window.addEventListener('focus-search', focus);
    return () => window.removeEventListener('focus-search', focus);
  });
  $: input = q;
  let debounce: ReturnType<typeof setTimeout>;
  function onInput() {
    clearTimeout(debounce);
    debounce = setTimeout(() => {
      const t = input.trim();
      push('/search' + (t ? '?q=' + encodeURIComponent(t) : ''));
    }, 300);
  }
  $: hasResults = Object.values(results).some((v) => (v as unknown[])?.length);
  // Запрос в любых двойных кавычках (в т.ч. типографских “…”) → сервер ищет
  // точную фразу без учёта регистра; показываем это явно.
  $: exactMode = /^["“”„‟«»].+["“”„‟«»]$/.test(q.trim());
  function initial(name: string): string {
    return (name || '?').trim().charAt(0).toUpperCase();
  }

  // View mode: rich cards or the compact text list; persisted across visits.
  let view: 'cards' | 'list' = (localStorage.getItem('searchView') as 'cards' | 'list') || 'cards';
  function setView(v: 'cards' | 'list') {
    view = v;
    localStorage.setItem('searchView', v);
  }
</script>

<div class="head">
  <h1>Поиск</h1>
  <div class="views">
    <button class:active={view === 'cards'} on:click={() => setView('cards')}><Icon name="grid" size={14} /> Плитка</button>
    <button class:active={view === 'list'} on:click={() => setView('list')}><Icon name="list" size={14} /> Список</button>
  </div>
</div>
<input class="searchbox" type="search" placeholder="Треки, альбомы, исполнители, видео… (в «кавычках» — точное совпадение)" bind:this={searchEl} bind:value={input} on:input={onInput} />
{#if exactMode}
  <p class="alltip">Точная фраза: порядок слов сохраняется, регистр не учитывается</p>
{/if}
{#if typ}
  <p class="alltip"><a href={'#/search?q=' + encodeURIComponent(q)}>← Все группы</a> · показаны все результаты группы</p>
{/if}
{#if error}<p class="err">{error}</p>{/if}
{#if loading && !hasResults}
  <div class="skels">{#each Array(4) as _, i (i)}<div class="skeleton srow"></div>{/each}</div>
{/if}
{#if q && !hasResults && !error && !loading}
  <p class="muted empty">По запросу «{q}» ничего не найдено.</p>
{/if}

{#if results.artists?.length}
  <h2>Исполнители{#if results.more?.artists}<a class="alllink" href={allHref('artists')}>Все результаты →</a>{/if}</h2>
  {#if view === 'list'}
    <ul>
      {#each results.artists as a (a.id)}<li><a href={'#/music/artists/' + a.id}>{a.name}</a></li>{/each}
    </ul>
  {:else}
  <div class="row">
    {#each results.artists as a (a.id)}
      <a class="artist" href={'#/music/artists/' + a.id}>
        <span class="face">
          {#if a.has_image}
            <img src={`/api/v1/covers/${a.id}?size=128`} alt="" loading="lazy" use:coverFallback={'artist'} />
          {:else if a.cover_album_id}
            <img src={`/api/v1/covers/${a.cover_album_id}?size=128`} alt="" loading="lazy" use:coverFallback={'artist'} />
          {:else}
            <span class="letter">{initial(a.name)}</span>
          {/if}
        </span>
        <span class="nm">{a.name}</span>
      </a>
    {/each}
  </div>
  {/if}
{/if}

{#if results.albums?.length}
  <h2>Альбомы{#if results.more?.albums}<a class="alllink" href={allHref('albums')}>Все результаты →</a>{/if}</h2>
  {#if view === 'list'}
    <ul>
      {#each results.albums as a (a.id)}
        <li>
          <a href={'#/music/albums/' + a.id}>{a.title}</a>
          {#if a.artist_name}<span class="muted"> — {a.artist_name}</span>{/if}
        </li>
      {/each}
    </ul>
  {:else}
  <div class="row">
    {#each results.albums as a (a.id)}
      <div class="albumwrap">
        <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
      </div>
    {/each}
  </div>
  {/if}
{/if}

{#if results.tracks?.length}
  <h2>Треки{#if results.more?.tracks}<a class="alllink" href={allHref('tracks')}>Все результаты →</a>{/if}</h2>
  <TrackList tracks={results.tracks} compact />
{/if}

{#if results.section_folders?.length}
  <h2>Подкасты и аудиокниги{#if results.more?.section_folders}<a class="alllink" href={allHref('section_folders')}>Все результаты →</a>{/if}</h2>
  {#if view === 'list'}
    <ul>
      {#each results.section_folders as f (f.section_id + f.title)}
        <li>
          <a href={nodeHref(f)}>{f.title}</a>
          <span class="muted"> · {f.subtitle}{#if f.count} · {f.count}{/if}</span>
        </li>
      {/each}
    </ul>
  {:else}
  <div class="row">
    {#each results.section_folders as f (f.section_id + f.title)}
      <a class="vcard" href={nodeHref(f)}>
        <span class="vthumb square">
          {#if f.cover}
            <img src={`/api/v1/covers/${f.cover}?size=512`} alt="" loading="lazy" use:coverFallback={'music'} />
          {:else}
            <Icon name="folder" size={26} />
          {/if}
        </span>
        <span class="vtitle">{f.title}</span>
        <span class="vsub muted">{f.subtitle}{#if f.count} · {f.count}{/if}</span>
      </a>
    {/each}
  </div>
  {/if}
{/if}

{#if results.section_tracks?.length}
  <h2>Эпизоды{#if results.more?.section_tracks}<a class="alllink" href={allHref('section_tracks')}>Все результаты →</a>{/if}</h2>
  <ul class="eplist">
    {#each results.section_tracks as h (h.id)}
      <li>
        <button class="icon" title="Прослушать" on:click={() => engine.playQueue([h], 0)}>
          <Icon name="play" size={14} />
        </button>
        <span class="eptitle">{h.title}</span>
        <a class="epctx muted" href={sectionHref(h)}
          >{h.section_name}{#if h.group} › {h.group}{/if}</a
        >
      </li>
    {/each}
  </ul>
{/if}

{#if results.video_containers?.length}
  <h2>Видео-разделы{#if results.more?.video_containers}<a class="alllink" href={allHref('video_containers')}>Все результаты →</a>{/if}</h2>
  {#if view === 'list'}
    <ul>
      {#each results.video_containers as c (c.id)}
        <li><a href={'#/video/containers/' + c.id}>{c.title}</a>{#if c.label}<span class="muted"> · {c.label}</span>{/if}</li>
      {/each}
    </ul>
  {:else}
  <div class="row">
    {#each results.video_containers as c (c.id)}
      <a class="vcard" href={'#/video/containers/' + c.id}>
        <span class="vthumb">
          {#if c.cover_id}
            <img src={`/api/v1/covers/${c.cover_id}?size=512`} alt="" loading="lazy" use:coverFallback={'film'} />
          {:else}
            <Icon name="folder" size={26} />
          {/if}
        </span>
        <span class="vtitle">{c.title}</span>
        {#if c.label}<span class="vsub muted">{c.label}</span>{/if}
      </a>
    {/each}
  </div>
  {/if}
{/if}

{#if results.video_items?.length}
  <h2>Видео{#if results.more?.video_items}<a class="alllink" href={allHref('video_items')}>Все результаты →</a>{/if}</h2>
  {#if view === 'list'}
    <ul>
      {#each results.video_items as v (v.id)}
        <li><a href={'#/video/items/' + v.id}>{v.title}</a>{#if v.year}<span class="muted"> ({v.year})</span>{/if}</li>
      {/each}
    </ul>
  {:else}
  <div class="row">
    {#each results.video_items as v (v.id)}
      <a class="vcard" href={'#/video/items/' + v.id}>
        <span class="vthumb">
          <img src={`/api/v1/covers/${v.id}?size=512&variant=wide`} alt="" loading="lazy" use:coverFallback={'film'} />
        </span>
        <span class="vtitle">{v.title}{#if v.year}<span class="muted"> ({v.year})</span>{/if}</span>
      </a>
    {/each}
  </div>
  {/if}
{/if}

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
  .views button.active {
    background: var(--accent);
    color: var(--accent-text);
    border-color: var(--accent);
  }
  .views {
    display: flex;
    gap: var(--space-2);
  }
  ul {
    list-style: none;
    padding: 0;
    margin: 0;
  }
  li {
    padding: 0.3rem 0;
    border-bottom: 1px solid var(--border);
  }
  .searchbox {
    width: min(520px, 100%);
    margin-bottom: var(--space-4);
    font-size: var(--fs-lg);
    padding: 0.55rem 0.8rem;
  }
  h2 {
    margin-top: var(--space-5);
  }
  .empty {
    padding: var(--space-6) 0;
    text-align: center;
  }
  .row {
    display: flex;
    gap: var(--space-4);
    overflow-x: auto;
    padding-bottom: var(--space-2);
  }
  .albumwrap {
    width: var(--tile);
    flex: 0 0 auto;
  }
  /* Artist chips */
  .artist {
    flex: 0 0 auto;
    width: 108px;
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    color: var(--text-primary);
    text-decoration: none;
  }
  .face {
    width: 88px;
    height: 88px;
    border-radius: var(--radius-pill);
    overflow: hidden;
    background: var(--bg-secondary);
    display: grid;
    place-items: center;
    box-shadow: var(--shadow-1);
  }
  .face img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .letter {
    font-size: var(--fs-xl);
    font-weight: var(--weight-bold);
    color: var(--text-secondary);
  }
  .artist .nm {
    margin-top: 0.4rem;
    font-size: var(--fs-sm);
    font-weight: var(--weight-semibold);
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .artist:hover .nm {
    color: var(--accent);
  }
  /* Video cards */
  .vcard {
    flex: 0 0 auto;
    width: 200px;
    color: var(--text-primary);
    text-decoration: none;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }
  .vthumb {
    aspect-ratio: 16 / 9;
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    overflow: hidden;
    display: grid;
    place-items: center;
    color: var(--text-secondary);
  }
  .vthumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .vtitle {
    font-size: var(--fs-sm);
    font-weight: var(--weight-semibold);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .vcard:hover .vtitle {
    color: var(--accent);
  }
  .vsub {
    font-size: var(--fs-xs);
  }
  .vthumb.square {
    aspect-ratio: 1 / 1;
  }
  .eplist {
    list-style: none;
    padding: 0;
  }
  .eplist li {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    padding: 0.3rem 0;
    border-bottom: 1px solid var(--border);
    min-width: 0;
  }
  .eplist .icon {
    display: inline-flex;
    padding: 0.25rem;
    min-width: 28px;
    min-height: 28px;
    border-radius: var(--radius-pill);
    background: none;
  }
  .eptitle {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .epctx {
    margin-left: auto;
    flex: 0 0 auto;
    font-size: var(--fs-xs);
  }
  .epctx:hover {
    color: var(--accent);
  }
  .skels {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  .skeleton.srow {
    height: 56px;
  }
  .alllink {
    margin-left: 0.75rem;
    font-size: 0.8rem;
    font-weight: 400;
  }
  .alltip {
    font-size: 0.85rem;
    color: var(--text-secondary);
    margin: 0.4rem 0 0;
  }
</style>
