<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Track, Album, Section } from '../api/types';
  import { engine } from '../audio/engine';
  import Section_ from '../lib/Section.svelte';
  import Card from '../lib/Card.svelte';
  import AlbumCard from '../lib/AlbumCard.svelte';
  import RadioSection from '../lib/RadioSection.svelte';

  interface GenreBlock {
    id: string;
    name: string;
    albums: Album[];
  }

  let playlistOfDay: Track[] = [];
  let genres: GenreBlock[] = [];
  let recent: Track[] = [];
  let favorites: Track[] = [];
  let sections: Section[] = [];

  async function fetchTracks(path: string, query: Record<string, string | number> = {}): Promise<Track[]> {
    try {
      return (await api.get<{ data: Track[] }>(path, query)).data ?? [];
    } catch {
      return [];
    }
  }

  onMount(async () => {
    try {
      const home = await api.get<{ playlist_of_day: Track[]; genres: GenreBlock[] }>('/music/home');
      playlistOfDay = home.playlist_of_day ?? [];
      genres = home.genres ?? [];
    } catch {
      playlistOfDay = [];
      genres = [];
    }
    recent = await fetchTracks('/sections/recent-added', { type: 'music', limit: 12 });
    try {
      favorites = (await api.get<ListResponse<Track>>('/favorites/tracks', { limit: 12 })).data ?? [];
    } catch {
      favorites = [];
    }
    try {
      sections = (await api.get<{ data: Section[] }>('/sections', { domain: 'music' })).data ?? [];
    } catch {
      sections = [];
    }
  });

  function cover(t: Track): string | undefined {
    return t.album_id ? `/api/v1/covers/${t.album_id}?size=512` : undefined;
  }
</script>

<h1>Музыка</h1>

{#if sections.length}
  <div class="chips">
    {#each sections as sec (sec.id)}
      <a class="chip" href={'#/music/sections/' + sec.id}>{sec.name} <span class="cnt">{sec.item_count}</span></a>
    {/each}
  </div>
{/if}

{#if playlistOfDay.length}
  <section class="section">
    <div class="pod-head">
      <h2>Плейлист дня</h2>
      <button class="primary" on:click={() => engine.playQueue(playlistOfDay, 0)}>▶ Слушать</button>
    </div>
    <div class="row">
      {#each playlistOfDay as t, i (t.id)}
        <Card
          title={t.title}
          subtitle={t.artist_name}
          cover={cover(t)}
          onClick={() => engine.playQueue(playlistOfDay, i)}
        />
      {/each}
    </div>
  </section>
{/if}

{#each genres as g (g.id)}
  <Section_ title={g.name}>
    {#each g.albums as a (a.id)}
      <div class="albumwrap">
        <AlbumCard
          id={a.id}
          title={a.title}
          artistId={a.artist_id}
          artistName={a.artist_name}
          artists={a.artists}
        />
      </div>
    {/each}
  </Section_>
{/each}

{#if recent.length}
  <Section_ title="Недавно добавленное">
    {#each recent as t, i (t.id)}
      <Card
        title={t.title}
        subtitle={t.artist_name}
        cover={cover(t)}
        onClick={() => engine.playQueue(recent, i)}
      />
    {/each}
  </Section_>
{/if}

{#if favorites.length}
  <Section_ title="Избранное">
    {#each favorites as t, i (t.id)}
      <Card
        title={t.title}
        subtitle={t.artist_name}
        cover={cover(t)}
        onClick={() => engine.playQueue(favorites, i)}
      />
    {/each}
  </Section_>
{/if}

<RadioSection />

<style>
  .section {
    margin-bottom: 1.5rem;
  }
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
  .pod-head {
    display: flex;
    align-items: center;
    gap: 1rem;
    margin: 0 0 0.6rem;
  }
  .pod-head h2 {
    font-size: 1.1rem;
    margin: 0;
  }
  .row {
    display: flex;
    gap: 1rem;
    overflow-x: auto;
    padding-bottom: 0.5rem;
  }
  /* Album tiles use the shared AlbumCard, which sizes to a grid cell; in the
     horizontal row we give each a fixed width so the cards line up. */
  .albumwrap {
    width: 160px;
    flex: 0 0 auto;
  }
</style>
