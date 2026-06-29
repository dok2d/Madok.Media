<script lang="ts">
  import { api } from '../api/client';
  import type { Movie, Section, Series, Track } from '../api/types';
  import VideoCard from '../lib/VideoCard.svelte';
  import TrackList from '../lib/TrackList.svelte';
  import { engine } from '../audio/engine';

  export let params: { id?: string } = {};

  let section: Section | null = null;
  let kind: 'movies' | 'series' | 'tracks' = 'movies';
  let movies: Movie[] = [];
  let series: Series[] = [];
  let tracks: Track[] = [];
  let error = '';

  let loadedId = '';
  $: if (params.id && params.id !== loadedId) {
    loadedId = params.id;
    void load(params.id);
  }

  async function load(id: string) {
    error = '';
    try {
      const res = await api.get<{
        section: Section;
        kind: 'movies' | 'series' | 'tracks';
        items: Movie[] | Series[] | Track[];
      }>('/sections/' + id);
      section = res.section;
      kind = res.kind;
      movies = [];
      series = [];
      tracks = [];
      if (kind === 'series') {
        series = (res.items as Series[]) ?? [];
      } else if (kind === 'tracks') {
        tracks = (res.items as Track[]) ?? [];
      } else {
        movies = (res.items as Movie[]) ?? [];
        primeAutoAdvance();
      }
    } catch (e) {
      error = (e as Error).message;
    }
  }

  // When a section auto-advances, remember its (optionally shuffled) play order
  // so MovieDetail can chain the next item once one finishes.
  function primeAutoAdvance() {
    if (!section) return;
    if (!section.auto_advance) {
      sessionStorage.removeItem('sectionPlayback');
      return;
    }
    let ids = movies.map((m) => m.id);
    if (section.shuffle) {
      for (let i = ids.length - 1; i > 0; i--) {
        const j = Math.floor(Math.random() * (i + 1));
        [ids[i], ids[j]] = [ids[j], ids[i]];
      }
    }
    sessionStorage.setItem('sectionPlayback', JSON.stringify({ ids, auto: true }));
  }

  const cover = (m: Movie) => (m.poster_path ? `/api/v1/covers/${m.id}?size=512` : undefined);
</script>

{#if error}<p class="err">{error}</p>{/if}
{#if section}
  <h1>{section.name}</h1>

  {#if kind === 'tracks'}
    {#if tracks.length === 0}
      <p class="muted">В этом разделе пока нет треков.</p>
    {:else}
      <div class="actions">
        <button class="primary" on:click={() => engine.playQueue(tracks, 0)}>▶ Воспроизвести</button>
        <button on:click={() => engine.appendToQueue(tracks)}>В очередь</button>
      </div>
      <TrackList {tracks} />
    {/if}
  {:else if kind === 'series'}
    <div class="grid posters">
      {#each series as s (s.id)}
        <a class="poster" href={'#/video/series/' + s.id}>
          <div class="art" style={`background-image:url('/api/v1/covers/${s.id}?size=512')`}></div>
          <span class="cap">{s.title}</span>
        </a>
      {/each}
    </div>
  {:else if movies.length === 0}
    <p class="muted">В этом разделе пока нет видео.</p>
  {:else if section.display_type === 'table_preview'}
    <table class="tbl">
      <tbody>
        {#each movies as m (m.id)}
          <tr>
            <td class="thumb">
              <a href={'#/video/movies/' + m.id}>
                {#if m.poster_path}
                  <img src={cover(m)} alt="" loading="lazy" />
                {:else}
                  <span class="ph">▶</span>
                {/if}
              </a>
            </td>
            <td><a href={'#/video/movies/' + m.id}>{m.title}{#if m.year} ({m.year}){/if}</a></td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else if section.display_type === 'list'}
    <ul class="list">
      {#each movies as m (m.id)}
        <li><a href={'#/video/movies/' + m.id}>{m.title}{#if m.year} ({m.year}){/if}</a></li>
      {/each}
    </ul>
  {:else if section.display_type === 'grid'}
    <div class="grid posters">
      {#each movies as m (m.id)}
        <a class="poster" href={'#/video/movies/' + m.id}>
          <div class="art" style={cover(m) ? `background-image:url('${cover(m)}')` : ''}>
            {#if !m.poster_path}<span class="ph">▶</span>{/if}
          </div>
          <span class="cap">{m.title}{#if m.year} ({m.year}){/if}</span>
        </a>
      {/each}
    </div>
  {:else}
    <!-- tiles: the WEB-style 16:9 preview grid -->
    <div class="grid tiles">
      {#each movies as m (m.id)}
        <VideoCard id={m.id} title={m.title} year={m.year} hasPoster={!!m.poster_path} />
      {/each}
    </div>
  {/if}
{/if}

<style>
  .actions {
    display: flex;
    gap: 0.5rem;
    margin: 0.5rem 0 1rem;
  }
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .grid {
    display: grid;
    gap: 1rem;
  }
  .posters {
    grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
  }
  .tiles {
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  }
  .poster {
    display: block;
    color: inherit;
    text-decoration: none;
  }
  .poster .art {
    aspect-ratio: 2 / 3;
    border-radius: 8px;
    background-size: cover;
    background-position: center;
    background-color: var(--bg-secondary);
    display: grid;
    place-items: center;
  }
  .poster .ph {
    font-size: 2rem;
    color: var(--text-secondary);
  }
  .poster .cap {
    display: block;
    margin-top: 0.35rem;
    font-size: 0.9rem;
    line-height: 1.2;
  }
  .poster:hover .cap {
    color: var(--accent);
  }
  .list {
    list-style: none;
    padding: 0;
  }
  .list li {
    padding: 0.4rem 0;
    border-bottom: 1px solid var(--border);
  }
  .tbl {
    width: 100%;
    border-collapse: collapse;
  }
  .tbl td {
    padding: 0.4rem 0.5rem;
    border-bottom: 1px solid var(--border);
    vertical-align: middle;
  }
  .tbl .thumb {
    width: 140px;
  }
  .tbl .thumb img {
    width: 140px;
    aspect-ratio: 16 / 9;
    object-fit: cover;
    border-radius: 6px;
    display: block;
  }
  .tbl .ph {
    color: var(--text-secondary);
  }
  a {
    color: inherit;
    text-decoration: none;
  }
  a:hover {
    color: var(--accent);
  }
</style>
