<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Movie } from '../api/types';
  import Section from '../lib/Section.svelte';
  import Card from '../lib/Card.svelte';

  let recent: Movie[] = [];
  let random: Movie[] = [];

  async function fetchList(path: string, query: Record<string, string | number>): Promise<Movie[]> {
    try {
      return (await api.get<{ data: Movie[] }>(path, query)).data ?? [];
    } catch {
      return [];
    }
  }

  onMount(async () => {
    [recent, random] = await Promise.all([
      fetchList('/sections/recent-added', { type: 'video', limit: 12 }),
      fetchList('/sections/random', { type: 'video', limit: 12 }),
    ]);
  });

  const cover = (m: Movie) => (m.poster_path ? `/api/v1/covers/${m.id}?size=512` : undefined);
</script>

<h1>Видео</h1>
<p><a href="#/video/movies">Все фильмы</a> · <a href="#/video/series">Все сериалы</a></p>

<Section title="Недавно добавленные фильмы" empty={recent.length === 0}>
  {#each recent as m (m.id)}
    <Card
      title={m.title}
      subtitle={m.year ? String(m.year) : undefined}
      cover={cover(m)}
      href={'#/video/movies/' + m.id}
    />
  {/each}
</Section>

<Section title="Случайное" empty={random.length === 0}>
  {#each random as m (m.id)}
    <Card
      title={m.title}
      subtitle={m.year ? String(m.year) : undefined}
      cover={cover(m)}
      href={'#/video/movies/' + m.id}
    />
  {/each}
</Section>
