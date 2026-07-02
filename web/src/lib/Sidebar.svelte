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
    { href: '#/music/tracks', label: 'Все треки' },
    { href: '#/music/genres', label: 'Жанры' },
    { href: '#/music/radio', label: 'Радио' },
  ];
  const videoBase: Item[] = [{ href: '#/video', label: 'Главная' }];

  $: groups = [
    { title: 'Музыка', items: [...musicBase, ...musicSections] },
    { title: 'Видео', items: [...videoBase, ...videoSections] },
    {
      title: 'Моё',
      items: [
        { href: '#/queue', label: 'Очередь' },
        { href: '#/favorites/tracks', label: 'Избранное' },
        { href: '#/history', label: 'История' },
        { href: '#/playlists', label: 'Плейлисты' },
      ],
    },
  ];

  function toItems(domain: 'music' | 'video', secs: Section[]): Item[] {
    // All content lives in custom sections now (no built-in sections remain).
    return secs.map((s) => ({ href: `#/${domain}/sections/${s.id}`, label: s.name }));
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

  // Long groups (7+ items) scroll inside a capped box with the scrollbar
  // hidden; this action keeps edge-fade hints honest — shown only towards the
  // side that actually has more content.
  function scrollEdges(node: HTMLElement) {
    const wrap = node.parentElement as HTMLElement;
    const update = () => {
      wrap.classList.toggle('more-above', node.scrollTop > 4);
      wrap.classList.toggle('more-below', node.scrollTop + node.clientHeight < node.scrollHeight - 4);
    };
    node.addEventListener('scroll', update, { passive: true });
    const ro = new ResizeObserver(update);
    ro.observe(node);
    const mo = new MutationObserver(update); // sections load async
    mo.observe(node, { childList: true });
    update();
    return {
      destroy() {
        node.removeEventListener('scroll', update);
        ro.disconnect();
        mo.disconnect();
      },
    };
  }
</script>

<nav class="sidebar">
  {#each groups as g (g.title)}
    <div class="group">
      <div class="group-title">{g.title}</div>
      <div class="itemswrap">
        <div class="items" class:scrolly={g.items.length > 6} use:scrollEdges>
          {#each g.items as it (it.href)}
            <a href={it.href} class:active={active(it.href, $location)}>{it.label}</a>
          {/each}
        </div>
        <div class="fade top" aria-hidden="true"></div>
        <div class="fade bottom" aria-hidden="true"></div>
      </div>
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
  .itemswrap {
    position: relative;
  }
  /* 7+ items: cap at ~6.5 rows — the half-visible row is itself the "there's
     more" affordance — and hide the scrollbar; fades below carry the hint. */
  .items.scrolly {
    max-height: calc(2.3rem * 6.5);
    overflow-y: auto;
    scrollbar-width: none;
  }
  .items.scrolly::-webkit-scrollbar {
    display: none;
  }
  .fade {
    position: absolute;
    left: 0;
    right: 0;
    height: 26px;
    pointer-events: none;
    opacity: 0;
    transition: opacity 0.15s ease;
  }
  .fade.top {
    top: 0;
    background: linear-gradient(var(--bg-secondary), transparent);
  }
  .fade.bottom {
    bottom: 0;
    background: linear-gradient(transparent, var(--bg-secondary));
  }
  /* Toggled from JS (classList in the scrollEdges action), hence :global. */
  .itemswrap:global(.more-above) .fade.top,
  .itemswrap:global(.more-below) .fade.bottom {
    opacity: 1;
  }
  .sidebar a.active {
    background: var(--accent);
    color: var(--accent-text);
  }
</style>
