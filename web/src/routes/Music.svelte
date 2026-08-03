<script lang="ts">
  import { coverPlaceholder } from '../lib/coverFallback';
  import { onMount } from 'svelte';
  import { swr } from '../lib/swr';
  import { api } from '../api/client';
  import type { Track, Album, Section, HomeBlock } from '../api/types';
  import Section_ from '../lib/Section.svelte';
  import AlbumCard from '../lib/AlbumCard.svelte';
  import MediaRow from '../lib/MediaRow.svelte';
  import Icon from '../lib/Icon.svelte';
  import { engine } from '../audio/engine';
  import { player, type WaveMood } from '../stores/player';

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
  // Listening-derived rows are shown as ALBUMS: a home tile that opens a track
  // instead of an album reads as broken navigation — the album page still lets
  // you play the exact track.
  let recentPlayedAlbums: Album[] = [];
  let mostPlayedAlbums: Album[] = [];
  let favoriteAlbums: Album[] = [];
  let discoverAlbums: Album[] = [];
  let wrapped: Record<string, string> = {};
  // "new" badge: the section gained items since the user last opened it
  // (SectionView stamps localStorage secSeen:<id> on visit).
  function hasNew(sec: Section): boolean {
    if (!sec.latest_added) return false;
    const seen = localStorage.getItem('secSeen:' + sec.id);
    return !seen || new Date(sec.latest_added).getTime() > Number(seen);
  }

  // albumsOf: unique albums of a track list, original order preserved.
  function albumsOf(tracks: Track[]): Album[] {
    const seen = new Set<string>();
    const out: Album[] = [];
    for (const t of tracks) {
      if (!t.album_id || seen.has(t.album_id)) continue;
      seen.add(t.album_id);
      out.push({
        id: t.album_id,
        title: t.album_title ?? '',
        artist_id: t.artist_id,
        artist_name: t.artist_name,
        artists: t.artists,
        year: t.year,
      } as Album);
    }
    return out;
  }
  async function albumsRow(path: string, query?: Record<string, string | number>): Promise<Album[]> {
    try {
      const data = (await api.get<{ data: Track[] }>(path, query)).data ?? [];
      return albumsOf(data);
    } catch {
      return [];
    }
  }
  // Wave mood: persisted so the tile plays the last chosen mood with one tap.
  type Mood = WaveMood;
  // Короткие ярлыки: настроения живут ВНУТРИ тайла волны (3×2 сетка).
  const MOODS: { key: Mood; label: string }[] = [
    { key: 'relax', label: 'Релакс' },
    { key: 'calm', label: 'Спокойно' },
    { key: 'work', label: 'Работа' },
    { key: 'party', label: 'Вечеринка' },
    { key: 'drive', label: 'Драйв' },
    { key: 'sport', label: 'Спорт' },
  ];
  let mood: Mood = (localStorage.getItem('waveMood') as Mood) || 'work';
  let topPlaylists: { id: string; name: string; cover_path?: string; plays: number }[] = [];
  function setMood(m: Mood) {
    mood = m;
    localStorage.setItem('waveMood', m);
    if ($player.wave) void engine.playWave(m); // switch the running wave in place
  }
  function toggleWave() {
    // Иконка на тайле — play/pause, значит и действие такое: пауза/возврат
    // играющей волны, а не сброс режима (выключить волну — чипом в плеере).
    if ($player.wave) void engine.togglePlay();
    else void engine.playWave(mood);
  }

  onMount(async () => {
    // Все ряды независимы и грузятся параллельно; каждый — через swr:
    // последний снапшот из localStorage рисуется мгновенно, свежие данные
    // добегают фоном и заменяют его.
    type Home = {
      playlist_of_day: Track[];
      genres: GenreBlock[];
      home_sections: HomeBlock[];
      wrapped?: Record<string, string>;
      top_playlists?: { id: string; name: string; cover_path?: string; plays: number }[];
    };
    const homeReq = swr<Home>('music:home', () => api.get('/music/home'), (home) => {
      playlistOfDay = home.playlist_of_day ?? [];
      genres = home.genres ?? [];
      homeSections = home.home_sections ?? [];
      wrapped = home.wrapped ?? {};
      topPlaylists = home.top_playlists ?? [];
    });
    const albumsReq = swr<{ data: Album[] }>(
      'music:recent-albums',
      () => api.get('/albums', { sort: 'recently_added', order: 'desc', limit: 18 }),
      (r) => (recentAlbums = r.data ?? []),
    );
    const sectionsReq = swr<{ data: Section[] }>(
      'music:sections',
      () => api.get('/sections', { domain: 'music' }),
      (r) => (sections = r.data ?? []),
    );
    // Personalised / discovery rows from existing endpoints — as album tiles.
    // «Открыть новое» — albums the user has never played, taste-ranked server-side.
    const rows = swr<Album[][]>(
      'music:rows',
      () =>
        Promise.all([
          albumsRow('/sections/recent-played', { limit: 30 }),
          albumsRow('/sections/most-played', { limit: 30 }),
          albumsRow('/favorites/tracks', { limit: 30 }),
          api
            .get<{ data: Album[] }>('/music/discover', { limit: 18 })
            .then((r) => r.data ?? [])
            .catch(() => [] as Album[]),
        ]),
      (r) => {
        [recentPlayedAlbums, mostPlayedAlbums, favoriteAlbums, discoverAlbums] = r;
      },
    );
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
      <a class="chip" href={'#/music/sections/' + sec.id}>
        {sec.name} <span class="cnt">{sec.item_count}</span>
        {#if hasNew(sec)}<span class="newbadge">новое</span>{/if}
      </a>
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

<!-- «Моя волна» (с настроениями внутри) + «Плейлист дня» + топ-плейлисты. -->
<div class="featured">
  <div class="wavetile" class:playing={!!$player.wave}>
    <div class="waveart">
      <button class="wavemain" on:click={toggleWave} aria-label="Моя волна">
        <span class="badge"><Icon name="wave" size={14} /> Моя волна</span>
        <span class="playbtn"><Icon name={$player.wave && $player.isPlaying ? 'pause' : 'play'} size={22} /></span>
      </button>
      <div class="moods">
        {#each MOODS as m (m.key)}
          <button class="mood" class:on={mood === m.key} on:click={() => setMood(m.key)}>{m.label}</button>
        {/each}
      </div>
    </div>
    <span class="cap">Моя волна · {MOODS.find((m) => m.key === mood)?.label ?? ''}</span>
  </div>
  {#if playlistOfDay.length}
    <a class="pod" href="#/music/playlist-of-day">
      <div
        class="art"
        style={podCover ? `background-image:url('/api/v1/covers/${podCover}?size=512'), url('${coverPlaceholder('music')}')` : ''}
        class:gradient={!podCover}
      >
        <span class="badge"><Icon name="star" size={14} /> Плейлист дня</span>
      </div>
      <span class="cap">Плейлист дня</span>
    </a>
  {/if}
  {#each topPlaylists as tp (tp.id)}
    <a class="pod" href={'#/playlists/' + tp.id}>
      <div
        class="art"
        style={tp.cover_path ? `background-image:url('/api/v1/covers/${tp.cover_path}?size=512'), url('${coverPlaceholder('playlist')}')` : ''}
        class:gradient2={!tp.cover_path}
      >
        <span class="badge"><Icon name="list-music" size={14} /> Часто слушаю</span>
      </div>
      <span class="cap">{tp.name}</span>
    </a>
  {/each}
</div>

{#if recentPlayedAlbums.length}
  <Section_ title="Недавно слушали">
    {#each recentPlayedAlbums as a (a.id)}
      <div class="albumwrap">
        <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
      </div>
    {/each}
  </Section_>
{/if}
{#if favoriteAlbums.length}
  <Section_ title="Избранное" href="#/favorites">
    {#each favoriteAlbums as a (a.id)}
      <div class="albumwrap">
        <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
      </div>
    {/each}
  </Section_>
{/if}

{#if mostPlayedAlbums.length}
  <Section_ title="Часто слушаете">
    {#each mostPlayedAlbums as a (a.id)}
      <div class="albumwrap">
        <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
      </div>
    {/each}
  </Section_>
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

{#if discoverAlbums.length}
  <Section_ title="Открыть новое">
    {#each discoverAlbums as a (a.id)}
      <div class="albumwrap">
        <AlbumCard id={a.id} title={a.title} artistId={a.artist_id} artistName={a.artist_name} artists={a.artists} year={a.year} />
      </div>
    {/each}
  </Section_>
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

{#if !genres.length && !recentAlbums.length && !playlistOfDay.length && !homeSections.length && !recentPlayedAlbums.length && !favoriteAlbums.length}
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
  .newbadge {
    font-size: var(--fs-xs);
    background: var(--accent);
    color: var(--accent-text);
    padding: 0 0.4rem;
    border-radius: var(--radius-pill);
  }
  .featured {
    margin-bottom: 1.5rem;
    display: flex;
    gap: 1rem;
    align-items: flex-start;
    overflow-x: auto;
    padding-bottom: 0.3rem;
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
    flex: 0 0 auto;
    width: 180px;
  }
  /* Настроения — часть тайла: сетка 3×2 внутри того же градиентного квадрата. */
  .waveart {
    display: flex;
    flex-direction: column;
    width: 180px;
    aspect-ratio: 1 / 1;
    border-radius: var(--radius-md);
    background-image: linear-gradient(160deg, #7c3aed, var(--accent));
    overflow: hidden;
  }
  .wavemain {
    flex: 1;
    position: relative;
    border: none;
    background: none;
    padding: 0.5rem;
    display: flex;
    align-items: flex-start;
    cursor: pointer;
  }
  .wavetile.playing .waveart {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .wavetile .cap {
    display: block;
    margin-top: 0.35rem;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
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
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 4px;
    padding: 6px;
  }
  .mood {
    font-size: 0.64rem;
    padding: 3px 2px;
    border: none;
    border-radius: var(--radius-pill);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    text-align: center;
    background: rgba(0, 0, 0, 0.35);
    color: #fff;
  }
  .mood:hover {
    background: rgba(0, 0, 0, 0.55);
  }
  .mood.on {
    background: #fff;
    color: #6d28d9;
    font-weight: 700;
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
  .pod .art.gradient2 {
    background-image: linear-gradient(135deg, #0f766e, #22c55e);
  }
  .pod {
    flex: 0 0 auto;
  }
  .pod .cap {
    max-width: 180px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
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
