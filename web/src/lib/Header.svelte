<script lang="ts">
  import { onMount } from 'svelte';
  import { push } from 'svelte-spa-router';
  import { user } from '../stores/auth';
  import { api } from '../api/client';
  import { register } from '../stores/hotkeys';
  import { clickOutside } from './clickOutside';
  import Avatar from './Avatar.svelte';
  import Icon from './Icon.svelte';

  let q = '';
  let input: HTMLInputElement;
  let suggestions: string[] = [];
  let open = false;
  let debounce: ReturnType<typeof setTimeout>;
  let suggestSeq = 0; // drop late responses for a superseded query

  function onInput() {
    clearTimeout(debounce);
    debounce = setTimeout(async () => {
      const my = ++suggestSeq;
      if (q.trim().length < 2) {
        suggestions = [];
        open = false;
        return;
      }
      try {
        const res = await api.get<{ suggestions: string[] }>('/search/suggest', { q: q.trim() });
        if (my !== suggestSeq) return;
        suggestions = res.suggestions ?? [];
        open = suggestions.length > 0;
      } catch {
        suggestions = [];
      }
    }, 300);
  }

  function go(query: string) {
    open = false;
    if (query.trim()) push('/search?q=' + encodeURIComponent(query.trim()));
  }
  function submitSearch(e: Event) {
    e.preventDefault();
    go(q);
  }

  onMount(() => {
    const off = register('global', '/', () => input?.focus());
    return off;
  });
</script>

<header class="header">
  <a class="logo" href="#/music"><Icon name="music" size={16} /> Madok.Media</a>
  <form class="search" on:submit={submitSearch} autocomplete="off" use:clickOutside={() => (open = false)}>
    <input
      bind:this={input}
      type="search"
      placeholder="Поиск… ( / )"
      bind:value={q}
      on:input={onInput}
      on:focus={() => (open = suggestions.length > 0)}
      aria-label="Поиск"
      data-testid="global-search"
    />
    {#if open}
      <div class="suggest card">
        {#each suggestions as s}
          <button type="button" on:click={() => go(s)}>{s}</button>
        {/each}
        <button type="button" class="all" on:click={() => go(q)}>Все результаты «{q}»</button>
      </div>
    {/if}
  </form>
  <div class="right">
    <a class="profile" href="#/profile" title={$user?.username ?? 'Профиль'}>
      {#if $user}
        <Avatar userId={$user.id} username={$user.username} hasAvatar={$user.has_avatar} size={32} />
      {/if}
    </a>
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
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    white-space: nowrap;
  }
  .search {
    flex: 1;
    position: relative;
  }
  .search input {
    width: min(480px, 100%);
  }
  .suggest {
    position: absolute;
    top: 100%;
    left: 0;
    width: min(480px, 100%);
    z-index: var(--z-menu);
    display: flex;
    flex-direction: column;
    padding: 0.25rem;
    margin-top: 0.25rem;
    background: var(--bg-elevated);
    box-shadow: var(--shadow-2);
  }
  .suggest button {
    text-align: left;
    background: none;
    border: none;
    padding: 0.4rem 0.5rem;
    color: var(--text-primary);
    cursor: pointer;
    border-radius: 4px;
  }
  .suggest button:hover {
    background: var(--bg-secondary);
  }
  .suggest .all {
    border-top: 1px solid var(--border);
    color: var(--accent);
  }
  .right {
    display: flex;
    align-items: center;
    gap: 0.75rem;
  }
</style>
