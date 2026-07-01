<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Track, Album, Section, HomeBlock, MediaNode } from '../api/types';
  import Section_ from '../lib/Section.svelte';
  import AlbumCard from '../lib/AlbumCard.svelte';
  import MediaRow from '../lib/MediaRow.svelte';
  import { tracksToNodes } from '../lib/medianode';
  import Icon from '../lib/Icon.svelte';
  import { engine } from '../audio/engine';
  import { player } from '../stores/player';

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
  let wrapped: Record<string, string> = {};
  // Wave mood: persisted so the tile plays the last chosen mood with one tap.
  type Mood = 'calm' | 'work' | 'drive';
  const MOODS: { key: Mood; label: string }[] = [
    { key: 'calm', label: 'Спокойное' },
    { key: 'work', label: 'Рабочее' },
    { key: 'drive', label: 'Драйв' },
  ];
  let mood: Mood = (localStorage.getItem('waveMood') as Mood) || 'work';
  function setMood(m: Mood) {
    mood = m;
    localStorage.setItem('waveMood', m);
    if ($player.wave) void engine.playWave(m); // switch the running wave in place
  }
  function toggleWave() {
    if ($player.wave) engine.stopWave();
    else void engine.playWave(mood);
  }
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
        wrapped?: Record<string, string>;
      }>('/music/home')
      .then((home) => {
        playlistOfDay = home.playlist_of_day ?? [];
        genres = home.genres ?? [];
        homeSections = home.home_sections ?? [];
        wrapped = home.wrapped ?? {};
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

{#if wrapped.year || wrapped.season}
  <a class="wrapbanner" href="#/music/wrapped">
    <Icon name="trophy" size={20} />
    <span class="wt">
      {wrapped.year ?? wrapped.season}
      <span class="ws">Ваша музыка за период — треки, исполнители и жанры</span>
    </span>
    <Icon name="chevron-right" size={16} />
  </a>
{/if}

<!-- "Моя волна" + "Плейлист дня" — featured tiles. -->
<div class="featured">
  <div class="wavetile" class:playing={!!$player.wave}>
    <button class="waveart" on:click={toggleWave} aria-label="Моя волна">
      <span class="badge"><Icon name="wave" size={14} /> Моя волна</span>
      <span class="playbtn"><Icon name={$player.wave && $player.isPlaying ? 'pause' : 'play'} size={22} /></span>
    </button>
    <div class="moods">
      {#each MOODS as m (m.key)}
        <button class="mood" class:on={mood === m.key} on:click={() => setMood(m.key)}>{m.label}</button>
      {/each}
    </div>
  </div>
  {#if playlistOfDay.length}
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
  {/if}
</div>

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
    display: flex;
    gap: 1rem;
    align-items: flex-start;
    flex-wrap: wrap;
  }
  .wrapbanner {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.75rem 1rem;
    margin: 0 0 1.25rem;
    border-radius: var(--radius-md);
    background: linear-gradient(135deg, var(--accent-active), var(--accent));
    color: var(--accent-text);
    text-decoration: none;
    box-shadow: var(--shadow-1);
  }
  .wrapbanner:hover {
    color: var(--accent-text);
    box-shadow: var(--shadow-2);
  }
  .wrapbanner .wt {
    flex: 1;
    font-weight: var(--weight-semibold);
    display: flex;
    flex-direction: column;
  }
  .wrapbanner .ws {
    font-weight: 400;
    font-size: var(--fs-sm);
    opacity: 0.85;
  }
  .wavetile {
    width: 180px;
  }
  .waveart {
    display: flex;
    width: 180px;
    aspect-ratio: 1 / 1;
    border: none;
    border-radius: var(--radius-md);
    background-image: linear-gradient(160deg, #7c3aed, var(--accent));
    position: relative;
    align-items: flex-end;
    padding: 0.5rem;
    cursor: pointer;
  }
  .wavetile.playing .waveart {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .waveart .badge {
    font-size: 0.8rem;
    font-weight: 600;
    color: #fff;
    background: rgba(0, 0, 0, 0.45);
    padding: 0.15rem 0.45rem;
    border-radius: var(--radius-sm);
  }
  .waveart .playbtn {
    position: absolute;
    top: 50%;
    left: 50%;
    transform: translate(-50%, -50%);
    width: 52px;
    height: 52px;
    border-radius: var(--radius-pill);
    background: rgba(0, 0, 0, 0.4);
    color: #fff;
    display: grid;
    place-items: center;
  }
  .waveart:hover .playbtn {
    background: rgba(0, 0, 0, 0.6);
  }
  .moods {
    display: flex;
    gap: 0.3rem;
    margin-top: 0.35rem;
    flex-wrap: wrap;
  }
  .mood {
    font-size: var(--fs-xs);
    padding: 0.2rem 0.55rem;
    border-radius: var(--radius-pill);
  }
  .mood.on {
    background: var(--accent);
    color: var(--accent-text);
    border-color: var(--accent);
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
    width: var(--tile);
    flex: 0 0 auto;
  }
  .muted {
    color: var(--text-secondary);
    max-width: 640px;
  }
</style>
