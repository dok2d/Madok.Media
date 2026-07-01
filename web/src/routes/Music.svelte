<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Track, Album, Section, HomeBlock, MediaNode } from '../api/types';
  import Section_ from '../lib/Section.svelte';
  import AlbumCard from '../lib/AlbumCard.svelte';
  import MediaRow from '../lib/MediaRow.svelte';
  import { tracksToNodes } from '../lib/medianode';
  import Icon from '../lib/Icon.svelte';

  interface GenreBlock {
    id: string;
    name: string;
    albums: Album[];
  }

  let playlistOfDay: Track[] = [];
  let genres: GenreBlock[] = [];
  let homeSections: HomeBlock[] = [];
  let sections: Section[] = [];
  let recentAlbums: Album[] = [];
  // Extra "feed" rows built from existing endpoints (shown only when non-empty).
  let recentPlayed: MediaNode[] = [];
  let mostPlayed: MediaNode[] = [];
  let favorites: MediaNode[] = [];
  let discover: MediaNode[] = [];

  async function tracksRow(path: string, query?: Record<string, string | number>): Promise<MediaNode[]> {
    try {
      const data = (await api.get<{ data: Track[] }>(path, query)).data ?? [];
      return tracksToNodes(data);
    } catch {
      return [];
    }
  }

  onMount(async () => {
    // All rows are independent — fetch them concurrently instead of a waterfall.
    const homeReq = api
      .get<{
        playlist_of_day: Track[];
        genres: GenreBlock[];
        home_sections: HomeBlock[];
      }>('/music/home')
      .then((home) => {
        playlistOfDay = home.playlist_of_day ?? [];
        genres = home.genres ?? [];
        homeSections = home.home_sections ?? [];
      })
      .catch(() => {
        playlistOfDay = [];
        genres = [];
      });
    const albumsReq = api
      .get<{ data: Album[] }>('/albums', { sort: 'recently_added', order: 'desc', limit: 18 })
      .then((r) => {
        recentAlbums = r.data ?? [];
      })
      .catch(() => {
        recentAlbums = [];
      });
    const sectionsReq = api
      .get<{ data: Section[] }>('/sections', { domain: 'music' })
      .then((r) => {
        sections = r.data ?? [];
      })
      .catch(() => {
        sections = [];
      });
    // Personalised / discovery rows from existing endpoints.
    const rows = Promise.all([
      tracksRow('/sections/recent-played', { limit: 18 }),
      tracksRow('/sections/most-played', { limit: 18 }),
      tracksRow('/favorites/tracks', { limit: 18 }),
      tracksRow('/sections/random', { limit: 18 }),
    ]).then((r) => {
      [recentPlayed, mostPlayed, favorites, discover] = r;
    });
    await Promise.all([homeReq, albumsReq, sectionsReq, rows]);
  });

  // The day's playlist is shown as a single tile; its artwork is the first
  // track's album cover.
  $: podCover = playlistOfDay.find((t) => t.album_id)?.album_id;
</script>

<h1>Музыка</h1>

{#if sections.filter((s) => !s.is_builtin).length}
  <div class="chips">
    {#each sections.filter((s) => !s.is_builtin) as sec (sec.id)}
      <a class="chip" href={'#/music/sections/' + sec.id}>{sec.name} <span class="cnt">{sec.item_count}</span></a>
    {/each}
  </div>
{/if}

<!-- "Плейлист дня" — a single tile among the page's cells, not its own row. -->
{#if playlistOfDay.length}
  <div class="featured">
    <a class="pod" href="#/music/playlist-of-day">
      <div
        class="art"
        style={podCover ? `background-image:url('/api/v1/covers/${podCover}?size=512')` : ''}
        class:gradient={!podCover}
      >
        <span class="badge"><Icon name="star" size={14} /> Плейлист дня</span>
      </div>
      <span class="cap">Плейлист дня</span>
    </a>
  </div>
{/if}

{#if recentPlayed.length}
  <MediaRow title="Недавно слушали" nodes={recentPlayed} />
{/if}
{#if favorites.length}
  <MediaRow title="Избранное" nodes={favorites} href="#/favorites" />
{/if}

{#if recentAlbums.length}
  <Section_ title="Недавно добавленные" href="#/music/albums">
    {#each recentAlbums as a (a.id)}
      <div class="albumwrap">
        <AlbumCard
          id={a.id}
          title={a.title}
          artistId={a.artist_id}
          artistName={a.artist_name}
          artists={a.artists}
          year={a.year}
        />
      </div>
    {/each}
  </Section_>
{/if}

{#if mostPlayed.length}
  <MediaRow title="Часто слушаете" nodes={mostPlayed} />
{/if}

{#each genres as g (g.id)}
  <Section_ title={g.name} href={'#/music/genres/' + g.id}>
    {#each g.albums as a (a.id)}
      <div class="albumwrap">
        <AlbumCard
          id={a.id}
          title={a.title}
          artistId={a.artist_id}
          artistName={a.artist_name}
          artists={a.artists}
          year={a.year}
        />
      </div>
    {/each}
  </Section_>
{/each}

{#each homeSections as hs (hs.section.id)}
  <MediaRow title={hs.section.name} nodes={hs.nodes} href={'#/music/sections/' + hs.section.id} />
{/each}

{#if discover.length}
  <MediaRow title="Открыть новое" nodes={discover} />
{/if}

{#if !genres.length && !recentAlbums.length && !playlistOfDay.length && !homeSections.length && !recentPlayed.length && !favorites.length}
  <p class="muted">
    Каталог музыки пуст. Добавьте аудио в Сканере — здесь появятся подборки по вашим жанрам и недавние
    альбомы.
  </p>
{/if}

<style>
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin: 0.5rem 0 1.25rem;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.35rem 0.75rem;
    border-radius: 999px;
    background: var(--bg-secondary);
    color: var(--text-primary);
    text-decoration: none;
    font-size: 0.9rem;
  }
  .chip:hover {
    color: var(--accent);
  }
  .chip .cnt {
    color: var(--text-secondary);
    font-size: 0.8rem;
  }
  .featured {
    margin-bottom: 1.5rem;
  }
  .pod {
    display: inline-block;
    width: 180px;
    color: inherit;
    text-decoration: none;
  }
  .pod .art {
    aspect-ratio: 1 / 1;
    border-radius: 8px;
    background-size: cover;
    background-position: center;
    background-color: var(--bg-secondary);
    position: relative;
    display: flex;
    align-items: flex-end;
    padding: 0.5rem;
  }
  .pod .art.gradient {
    background-image: linear-gradient(135deg, var(--accent-active), var(--accent));
  }
  .pod .badge {
    font-size: 0.8rem;
    font-weight: 600;
    color: #fff;
    background: rgba(0, 0, 0, 0.45);
    padding: 0.15rem 0.45rem;
    border-radius: 6px;
  }
  .pod .cap {
    display: block;
    margin-top: 0.35rem;
    font-weight: 600;
  }
  .pod:hover .cap {
    color: var(--accent);
  }
  .albumwrap {
    width: 160px;
    flex: 0 0 auto;
  }
  .muted {
    color: var(--text-secondary);
    max-width: 640px;
  }
</style>
