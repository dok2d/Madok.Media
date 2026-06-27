<script lang="ts">
  import { push } from 'svelte-spa-router';
  import { theme, setTheme, type Theme } from '../stores/theme';
  import { user } from '../stores/auth';

  let q = '';
  function submitSearch(e: Event) {
    e.preventDefault();
    if (q.trim()) push('/search?q=' + encodeURIComponent(q.trim()));
  }
  function cycleTheme() {
    const order: Theme[] = ['light', 'dark', 'system'];
    const idx = order.indexOf($theme);
    setTheme(order[(idx + 1) % order.length]);
  }
</script>

<header class="header">
  <a class="logo" href="#/music">♪ Media</a>
  <form class="search" on:submit={submitSearch}>
    <input type="search" placeholder="Поиск…" bind:value={q} aria-label="Поиск" data-testid="global-search" />
  </form>
  <div class="right">
    <button on:click={cycleTheme} title="Тема: {$theme}">
      {#if $theme === 'light'}☀️{:else if $theme === 'dark'}🌙{:else}🖥️{/if}
    </button>
    <a class="profile" href="#/profile">{$user?.username ?? 'profile'}</a>
  </div>
</header>

<style>
  .header {
    grid-area: header;
    display: flex;
    align-items: center;
    gap: 1rem;
    padding: 0 1rem;
    border-bottom: 1px solid var(--border);
    background: var(--bg-secondary);
  }
  .logo {
    font-weight: 700;
    color: var(--text-primary);
  }
  .search {
    flex: 1;
  }
  .search input {
    width: min(480px, 100%);
  }
  .right {
    display: flex;
    align-items: center;
    gap: 0.75rem;
  }
</style>
