<script lang="ts">
  // Shared dropdown menu. The anchor (parent element) must be position:relative.
  // Replaces the four hand-rolled copies in TrackList/Player/Playlists/PlaylistDetail.
  import { createEventDispatcher } from 'svelte';
  import { clickOutside } from './clickOutside';

  export let align: 'left' | 'right' | 'center' = 'right';
  export let direction: 'down' | 'up' = 'down';
  export let minWidth = '180px';

  const dispatch = createEventDispatcher<{ close: void }>();
</script>

<div
  class="menu {align} {direction}"
  style={`min-width:${minWidth}`}
  use:clickOutside={() => dispatch('close')}
  role="menu"
>
  <slot />
</div>

<style>
  .menu {
    position: absolute;
    z-index: var(--z-menu);
    display: flex;
    flex-direction: column;
    padding: var(--space-1);
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-2);
    animation: menu-in 0.12s ease-out;
  }
  @keyframes menu-in {
    from {
      opacity: 0;
      transform: translateY(-4px);
    }
    to {
      opacity: 1;
      transform: none;
    }
  }
  .down {
    top: 100%;
    margin-top: 4px;
  }
  .up {
    bottom: 100%;
    margin-bottom: 6px;
  }
  .up.center,
  .down.center {
    left: 50%;
    transform: translateX(-50%);
  }
  @keyframes menu-in-center {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }
  .center {
    animation-name: menu-in-center;
  }
  .right {
    right: 0;
  }
  .left {
    left: 0;
  }
  .menu :global(button),
  .menu :global(a) {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    text-align: left;
    background: none;
    border: none;
    padding: 0.45rem 0.6rem;
    color: var(--text-primary);
    cursor: pointer;
    border-radius: var(--radius-xs);
  }
  .menu :global(button:hover),
  .menu :global(a:hover) {
    background: var(--bg-secondary);
    color: var(--text-primary);
  }
  .menu :global(button.danger) {
    color: var(--danger);
  }
  .menu :global(button.on) {
    color: var(--accent);
  }
  .menu :global(.sep) {
    font-size: var(--fs-xs);
    color: var(--text-secondary);
    padding: 0.4rem 0.6rem 0.1rem;
  }
</style>
