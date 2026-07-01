<script lang="ts">
  import { querystring, push } from 'svelte-spa-router';
  import { api } from '../api/client';
  import type { Track, Album, Artist, Movie, Series } from '../api/types';
  import ArtistLinks from '../lib/ArtistLinks.svelte';

  interface EpisodeHit {
    id: string;
    title: string;
    series_id: string;
    series_title: string;
    season: number;
    number: number;
  }
  interface Results {
    artists?: Artist[];
    albums?: Album[];
    tracks?: Track[];
    movies?: Movie[];
    series?: Series[];
    episodes?: EpisodeHit[];
  }

  let q = '';
  let results: Results = {};
  let error = '';

  // Re-run search whenever the query string changes.
  $: {
    const next = new URLSearchParams($querystring).get('q') ?? '';
    if (next !== q) {
      q = next;
      runSearch(q);
    }
  }

  let searchSeq = 0; // drop late responses for a superseded query
  async function runSearch(query: string) {
    const my = ++searchSeq;
    error = '';
    results = {};
    if (!query) return;
    try {
      const res = await api.get<Results>('/search', { q: query });
      if (my !== searchSeq) return;
      results = res;
    } catch (e) {
      error = (e as Error).message;
    }
  }

  // Self-sufficient search field (the mobile shell has no search box).
  let input = '';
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
</script>

<h1>Поиск</h1>
<input class="searchbox" type="search" placeholder="Что ищем?" bind:value={input} on:input={onInput} />
{#if error}<p class="err">{error}</p>{/if}
{#if q && !hasResults && !error}<p class="muted">По запросу «{q}» ничего не найдено.</p>{/if}

{#if results.artists?.length}
  <h2>Исполнители</h2>
  <ul>
    {#each results.artists as a}<li><a href={'#/music/artists/' + a.id}>{a.name}</a></li>{/each}
  </ul>
{/if}
{#if results.albums?.length}
  <h2>Альбомы</h2>
  <ul>
    {#each results.albums as a}<li><a href={'#/music/albums/' + a.id}>{a.title}</a></li>{/each}
  </ul>
{/if}
{#if results.tracks?.length}
  <h2>Треки</h2>
  <ul>
    {#each results.tracks as t}
      <li>
        {#if t.album_id}<a href={`#/music/albums/${t.album_id}?track=${t.id}`}>{t.title}</a
          >{:else}{t.title}{/if}
        <span class="muted"
          >— <ArtistLinks artists={t.artists} artistId={t.artist_id} artistName={t.artist_name} muted /></span
        >
      </li>
    {/each}
  </ul>
{/if}
{#if results.movies?.length}
  <h2>Фильмы</h2>
  <ul>
    {#each results.movies as m}<li><a href={'#/video/movies/' + m.id}>{m.title}</a></li>{/each}
  </ul>
{/if}
{#if results.series?.length}
  <h2>Сериалы</h2>
  <ul>
    {#each results.series as s}<li><a href={'#/video/series/' + s.id}>{s.title}</a></li>{/each}
  </ul>
{/if}
{#if results.episodes?.length}
  <h2>Эпизоды</h2>
  <ul>
    {#each results.episodes as e}
      <li>
        <a href={'#/video/episodes/' + e.id}>{e.title}</a>
        <span class="muted">{e.series_title} · S{e.season}E{e.number}</span>
      </li>
    {/each}
  </ul>
{/if}

<style>
  .searchbox {
    width: min(480px, 100%);
    margin-bottom: 1rem;
  }
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  ul {
    list-style: none;
    padding: 0;
  }
  li {
    padding: 0.25rem 0;
  }
</style>
