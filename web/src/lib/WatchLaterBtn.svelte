<script lang="ts">
  // Bookmark toggle overlaying a video card (movie item or series container).
  // Filled accent state when the entry is already in «Смотреть позже».
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import {
    ensureWatchLater,
    toggleWatchLater,
    wlItems,
    wlContainers,
    type WLKind,
  } from '../stores/watchlater';

  export let kind: WLKind;
  export let id: string;

  $: added = kind === 'item' ? $wlItems.has(id) : $wlContainers.has(id);
  onMount(() => void ensureWatchLater());

  function onClick(e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    void toggleWatchLater(kind, id);
  }
</script>

<button
  class="wl"
  class:on={added}
  title={added ? 'Убрать из «Смотреть позже»' : 'Смотреть позже'}
  aria-pressed={added}
  on:click={onClick}
>
  <Icon name={added ? 'bookmark-filled' : 'bookmark'} size={14} />
</button>

<style>
  .wl {
    position: absolute;
    top: 0.4rem;
    right: 0.4rem;
    width: 28px;
    height: 28px;
    padding: 0;
    border: none;
    border-radius: var(--radius-pill);
    background: var(--overlay);
    color: #fff;
    display: grid;
    place-items: center;
    opacity: 0;
    transition: opacity 0.15s ease;
    z-index: 1;
  }
  :global(.cell:hover) .wl,
  :global(.poster:hover) .wl,
  .wl.on,
  .wl:focus-visible {
    opacity: 1;
  }
  .wl.on {
    color: var(--accent);
    background: rgba(0, 0, 0, 0.65);
  }
  .wl:hover {
    background: rgba(0, 0, 0, 0.75);
  }
</style>
