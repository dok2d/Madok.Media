<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { Movie, Section } from '../api/types';
  import Section_ from '../lib/Section.svelte';
  import Card from '../lib/Card.svelte';

  let recent: Movie[] = [];
  let random: Movie[] = [];
  let sections: Section[] = [];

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
    try {
      sections = (await api.get<{ data: Section[] }>('/sections', { domain: 'video' })).data ?? [];
    } catch {
      sections = [];
    }
  });

  const cover = (m: Movie) => (m.poster_path ? `/api/v1/covers/${m.id}?size=512` : undefined);
</script>

<h1>Видео</h1>
<p><a href="#/video/movies">Все фильмы</a> · <a href="#/video/series">Все сериалы</a> · <a href="#/video/web">Веб</a></p>

{#if sections.filter((s) => !s.is_builtin).length}
  <div class="chips">
    {#each sections.filter((s) => !s.is_builtin) as sec (sec.id)}
      <a class="chip" href={'#/video/sections/' + sec.id}>{sec.name} <span class="cnt">{sec.item_count}</span></a>
    {/each}
  </div>
{/if}

<Section_ title="Недавно добавленные фильмы" empty={recent.length === 0}>
  {#each recent as m (m.id)}
    <Card
      title={m.title}
      subtitle={m.year ? String(m.year) : undefined}
      cover={cover(m)}
      href={'#/video/movies/' + m.id}
    />
  {/each}
</Section_>

<Section_ title="Случайное" empty={random.length === 0}>
  {#each random as m (m.id)}
    <Card
      title={m.title}
      subtitle={m.year ? String(m.year) : undefined}
      cover={cover(m)}
      href={'#/video/movies/' + m.id}
    />
  {/each}
</Section_>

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
</style>
