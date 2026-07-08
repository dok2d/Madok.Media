<script lang="ts">
  import { location } from 'svelte-spa-router';
  import { user } from '../../stores/auth';
  import Sidebar from '../Sidebar.svelte';
  import Player from '../Player.svelte';
  import Avatar from '../Avatar.svelte';
  import Icon from '../Icon.svelte';
  import { clickOutside } from '../clickOutside';

  let drawer = false;
  let playerOpen = false; // expanded now-playing sheet
  let contentEl: HTMLElement;

  const tabs = [
    { href: '#/music', label: 'Музыка', icon: 'music' },
    { href: '#/video', label: 'Видео', icon: 'film' },
    { href: '#/search', label: 'Поиск', icon: 'search' },
    { href: '#/playlists', label: 'Плейлисты', icon: 'list-music' },
  ];
  $: cur = $location;
  // Close the drawer / now-playing sheet whenever navigation happens.
  let lastLoc = cur;
  $: if (cur !== lastLoc) {
    lastLoc = cur;
    drawer = false;
    playerOpen = false;
    // Новая страница начинается сверху: контейнер скролла общий, и без
    // сброса каждая страница открывалась на позиции предыдущей.
    contentEl?.scrollTo(0, 0);
  }
  // Музыкальные страницы, живущие вне префикса /music — вкладка «Музыка»
  // остаётся подсвеченной (очередь, избранное, история, дизлайки).
  const musicExtra = ['/queue', '/favorites', '/history', '/dislikes'];
  function tabActive(href: string): boolean {
    const p = href.replace('#', '');
    if (cur === p || cur.startsWith(p + '/')) return true;
    if (p === '/music') return musicExtra.some((e) => cur === e || cur.startsWith(e + '/'));
    return false;
  }
  // Повторный тап по активной вкладке: наверх страницы; для «Поиска» —
  // ещё и фокус в поле (грамматика мобильных приложений).
  function onTab(t: { href: string }) {
    if (!tabActive(t.href)) return;
    if (t.href === '#/search') window.dispatchEvent(new CustomEvent('focus-search'));
    contentEl?.scrollTo({ top: 0, behavior: 'smooth' });
  }
</script>

<div class="mshell">
  <header class="mheader">
    <button class="icon" on:click={() => (drawer = true)} aria-label="Меню"><Icon name="menu" size={22} /></button>
    <a class="logo" href="#/music">Madok</a>
    <span class="spacer"></span>
    <a class="prof" href="#/profile" aria-label="Профиль">
      {#if $user}<Avatar userId={$user.id} username={$user.username} hasAvatar={$user.has_avatar} size={30} />{/if}
    </a>
  </header>

  {#if drawer}
    <div class="scrim">
      <div class="drawer" use:clickOutside={() => (drawer = false)}>
        <Sidebar />
      </div>
    </div>
  {/if}

  <main class="mcontent" bind:this={contentEl}>
    <slot />
  </main>

  <!-- A single Player instance (it owns the <audio> element and hotkeys). It is a
       mini bar at the bottom and expands to a full sheet in place — no second
       instance, so no duplicate audio or shortcuts. -->
  <div class="playerhost" class:open={playerOpen}>
    {#if playerOpen}
      <div class="sheet-head">
        <button class="icon" on:click={() => (playerOpen = false)} aria-label="Свернуть"><Icon name="chevron-down" size={22} /></button>
        <span>Сейчас играет</span>
      </div>
    {/if}
    <Player mini={!playerOpen} on:expand={() => (playerOpen = true)} />
  </div>

  <nav class="tabbar" class:hidden={playerOpen}>
    {#each tabs as t (t.href)}
      <a href={t.href} class:active={tabActive(t.href)} on:click={() => onTab(t)}>
        <span class="ti"><Icon name={t.icon} size={20} /></span>
        <span class="tl">{t.label}</span>
      </a>
    {/each}
  </nav>
</div>

<style>
  .mshell {
    display: flex;
    flex-direction: column;
    /* 100vh на мобильных выше видимой области (адресная строка браузера) —
       нижнее меню «уплывало». dvh следует за реальной высотой. */
    height: 100vh;
    height: 100dvh;
  }
  .mheader {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0 0.75rem;
    height: 52px;
    border-bottom: 1px solid var(--border);
    background: var(--bg-secondary);
    flex: 0 0 auto;
  }
  .mheader .logo {
    font-weight: 700;
    color: var(--text-primary);
  }
  .mheader .spacer {
    flex: 1;
  }
  .icon {
    background: none;
    border: none;
    color: var(--text-primary);
    font-size: 1.3rem;
    padding: 0.35rem;
    cursor: pointer;
  }
  .prof {
    display: inline-flex;
  }
  .scrim {
    position: fixed;
    inset: 0;
    background: var(--overlay);
    z-index: var(--z-scrim);
    animation: fade-in 0.15s ease-out;
  }
  @keyframes fade-in {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }
  .drawer {
    width: 78%;
    max-width: 320px;
    height: 100%;
    background: var(--bg-secondary);
    overflow-y: auto;
    box-shadow: var(--shadow-3);
    animation: slide-in 0.18s ease-out;
  }
  @keyframes slide-in {
    from {
      transform: translateX(-100%);
    }
    to {
      transform: none;
    }
  }
  .mcontent {
    flex: 1;
    overflow-y: auto;
    padding: 0.9rem;
    /* leave room for mini-player + tab bar */
    padding-bottom: 0.9rem;
  }
  .playerhost {
    flex: 0 0 auto;
    border-top: 1px solid var(--border);
    background: var(--bg-secondary);
    width: 100%;
  }
  .playerhost.open {
    position: fixed;
    inset: 0;
    z-index: var(--z-sheet);
    animation: sheet-in 0.2s ease-out;
    background: var(--bg-primary);
    display: flex;
    flex-direction: column;
    overflow-y: auto;
  }
  .tabbar.hidden {
    display: none;
  }
  .tabbar {
    flex: 0 0 auto;
    display: flex;
    border-top: 1px solid var(--border);
    background: var(--bg-secondary);
    /* жестовая панель Android/iOS не должна перекрывать кнопки */
    padding-bottom: env(safe-area-inset-bottom, 0);
  }
  .tabbar a {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.1rem;
    padding: 0.45rem 0;
    color: var(--text-secondary);
    text-decoration: none;
    font-size: 0.7rem;
  }
  .tabbar a.active {
    color: var(--accent);
  }
  .tabbar .ti {
    font-size: 1.2rem;
  }
  .sheet-head {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.5rem 0.75rem;
    border-bottom: 1px solid var(--border);
  }
</style>
