<script lang="ts">
  import { onMount } from 'svelte';
  import { location } from 'svelte-spa-router';
  import { user } from '../stores/auth';
  import { api } from '../api/client';
  import type { Section } from '../api/types';

  type Item = { href: string; label: string };

  // Custom sections are appended to their domain group, loaded once.
  let musicSections: Item[] = [];
  let videoSections: Item[] = [];

  const musicBase: Item[] = [
    { href: '#/music', label: 'Главная' },
    { href: '#/music/artists', label: 'Исполнители' },
    { href: '#/music/albums', label: 'Альбомы' },
    { href: '#/music/tracks', label: 'Треки' },
    { href: '#/music/videos', label: 'Клипы' },
    { href: '#/music/genres', label: 'Жанры' },
    { href: '#/music/radio', label: 'Радио' },
  ];
  const videoBase: Item[] = [
    { href: '#/video', label: 'Главная' },
    { href: '#/video/movies', label: 'Фильмы' },
    { href: '#/video/series', label: 'Сериалы' },
    { href: '#/video/web', label: 'Web' },
  ];

  $: groups = [
    { title: 'Музыка', items: [...musicBase, ...musicSections] },
    { title: 'Видео', items: [...videoBase, ...videoSections] },
    {
      title: 'Моё',
      items: [
        { href: '#/queue', label: 'Очередь' },
        { href: '#/favorites/tracks', label: 'Избранное' },
        { href: '#/dislikes/tracks', label: 'Дизлайкнутое' },
        { href: '#/playlists', label: 'Плейлисты' },
      ],
    },
  ];

  function toItems(domain: 'music' | 'video', secs: Section[]): Item[] {
    return secs
      .filter((s) => !s.is_builtin) // builtin Series already has a base link
      .map((s) => ({ href: `#/${domain}/sections/${s.id}`, label: s.name }));
  }

  onMount(async () => {
    try {
      const [m, v] = await Promise.all([
        api.get<{ data: Section[] }>('/sections', { domain: 'music' }),
        api.get<{ data: Section[] }>('/sections', { domain: 'video' }),
      ]);
      musicSections = toItems('music', m.data ?? []);
      videoSections = toItems('video', v.data ?? []);
    } catch {
      /* sections are optional chrome */
    }
  });

  function active(href: string, loc: string): boolean {
    const path = href.replace('#', '');
    return loc === path;
  }
</script>

<nav class="sidebar">
  {#each groups as g}
    <div class="group">
      <div class="group-title">{g.title}</div>
      {#each g.items as it}
        <a href={it.href} class:active={active(it.href, $location)}>{it.label}</a>
      {/each}
    </div>
  {/each}
  {#if $user?.role === 'admin'}
    <div class="group">
      <div class="group-title">Админ</div>
      <a href="#/admin" class:active={active('#/admin', $location)}>Панель</a>
    </div>
  {/if}
</nav>

<style>
  .sidebar {
    grid-area: sidebar;
    border-right: 1px solid var(--border);
    background: var(--bg-secondary);
    padding: 1rem 0.5rem;
    overflow-y: auto;
  }
  .group {
    margin-bottom: 1.25rem;
  }
  .group-title {
    font-size: 0.75rem;
    text-transform: uppercase;
    color: var(--text-secondary);
    padding: 0 0.5rem 0.35rem;
  }
  .sidebar a {
    display: block;
    padding: 0.4rem 0.5rem;
    border-radius: 6px;
    color: var(--text-primary);
  }
  .sidebar a.active {
    background: var(--accent);
    color: var(--accent-text);
  }
</style>
