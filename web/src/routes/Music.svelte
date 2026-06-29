<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Track, Album } from '../api/types';
  import { engine } from '../audio/engine';
  import Section from '../lib/Section.svelte';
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
  });

  function cover(t: Track): string | undefined {
    return t.album_id ? `/api/v1/covers/${t.album_id}?size=512` : undefined;
  }
</script>

<h1>Музыка</h1>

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
  <Section title={g.name}>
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
  </Section>
{/each}

{#if recent.length}
  <Section title="Недавно добавленное">
    {#each recent as t, i (t.id)}
      <Card
        title={t.title}
        subtitle={t.artist_name}
        cover={cover(t)}
        onClick={() => engine.playQueue(recent, i)}
      />
    {/each}
  </Section>
{/if}

{#if favorites.length}
  <Section title="Избранное">
    {#each favorites as t, i (t.id)}
      <Card
        title={t.title}
        subtitle={t.artist_name}
        cover={cover(t)}
        onClick={() => engine.playQueue(favorites, i)}
      />
    {/each}
  </Section>
{/if}

<RadioSection />

<style>
  .section {
    margin-bottom: 1.5rem;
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
