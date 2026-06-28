<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import type { ListResponse, Track } from '../api/types';
  import { engine } from '../audio/engine';
  import Section from '../lib/Section.svelte';
  import Card from '../lib/Card.svelte';

  interface Block {
    title: string;
    list: Track[];
  }
  let blocks: Block[] = [
    { title: 'Недавно добавленное', list: [] },
    { title: 'Недавно прослушанное', list: [] },
    { title: 'Часто играемое', list: [] },
    { title: 'Случайное', list: [] },
    { title: 'Избранное', list: [] },
  ];

  async function fetchList(path: string, query: Record<string, string | number> = {}): Promise<Track[]> {
    try {
      const res = await api.get<{ data: Track[] }>(path, query);
      return res.data ?? [];
    } catch {
      return [];
    }
  }

  onMount(async () => {
    const [a, b, c, d] = await Promise.all([
      fetchList('/sections/recent-added', { type: 'music', limit: 12 }),
      fetchList('/sections/recent-played', { limit: 12 }),
      fetchList('/sections/most-played', { limit: 12 }),
      fetchList('/sections/random', { type: 'music', limit: 12 }),
    ]);
    let fav: Track[] = [];
    try {
      fav = (await api.get<ListResponse<Track>>('/favorites/tracks', { limit: 12 })).data ?? [];
    } catch {
      fav = [];
    }
    blocks = [
      { title: 'Недавно добавленное', list: a },
      { title: 'Недавно прослушанное', list: b },
      { title: 'Часто играемое', list: c },
      { title: 'Случайное', list: d },
      { title: 'Избранное', list: fav },
    ];
  });

  function cover(t: Track): string | undefined {
    return t.album_id ? `/api/v1/covers/${t.album_id}?size=512` : undefined;
  }
</script>

<h1>Музыка</h1>

{#each blocks as block (block.title)}
  <Section title={block.title} empty={block.list.length === 0}>
    {#each block.list as t, i (t.id)}
      <Card
        title={t.title}
        subtitle={t.artist_name}
        cover={cover(t)}
        onClick={() => engine.playQueue(block.list, i)}
      />
    {/each}
  </Section>
{/each}
