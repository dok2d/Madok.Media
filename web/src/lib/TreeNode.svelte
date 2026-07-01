<script lang="ts">
  import Icon from './Icon.svelte';
  import { api } from '../api/client';

  export let name: string;
  export let path: string;
  export let selectedPath: string;
  export let onSelect: (p: string) => void;

  let children: { name: string; path: string }[] | null = null;
  let open = false;
  let loading = false;

  async function toggle() {
    open = !open;
    if (open && children === null) {
      loading = true;
      try {
        children = (await api.get<{ dirs: { name: string; path: string }[] }>('/admin/scan/browse', { path }))
          .dirs ?? [];
      } catch {
        children = [];
      } finally {
        loading = false;
      }
    }
  }
</script>

<div class="node">
  <div class="row">
    <button class="tw" on:click={toggle} aria-label="Развернуть"><Icon name={open ? 'chevron-down' : 'chevron-right'} size={14} /></button>
    <button class="nm" class:sel={selectedPath === path} on:click={() => onSelect(path)}>{name}</button>
  </div>
  {#if open}
    <div class="children">
      {#if loading}<span class="muted">…</span>{/if}
      {#each children ?? [] as c (c.path)}
        <svelte:self name={c.name} path={c.path} {selectedPath} {onSelect} />
      {/each}
      {#if children && children.length === 0 && !loading}<span class="muted">нет подпапок</span>{/if}
    </div>
  {/if}
</div>

<style>
  .row {
    display: flex;
    align-items: center;
    gap: 0.25rem;
  }
  .tw {
    border: none;
    background: none;
    cursor: pointer;
    color: var(--text-secondary);
    width: 1.2rem;
  }
  .nm {
    border: none;
    background: none;
    cursor: pointer;
    color: var(--text-primary);
    text-align: left;
    padding: 0.15rem 0.3rem;
    border-radius: 4px;
  }
  .nm.sel {
    background: var(--accent);
    color: #fff;
  }
  .children {
    margin-left: 1rem;
  }
  .muted {
    color: var(--text-secondary);
    font-size: 0.8rem;
  }
</style>
