<script lang="ts">
  // Shared modal: overlay + surface, standard header with ✕, actions row,
  // Escape/overlay-click to close. Unifies EditModal/FileInfoModal/ModalHost.
  import { createEventDispatcher } from 'svelte';
  import Icon from './Icon.svelte';

  export let title = '';
  export let width = ''; // e.g. '560px'; default min 320px
  export let closable = true;
  // host=true lifts the dialog above regular modals (confirm/prompt host).
  export let host = false;

  const dispatch = createEventDispatcher<{ close: void }>();

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && closable) {
      e.stopPropagation();
      dispatch('close');
    }
  }
</script>

<svelte:window on:keydown={onKey} />

<div
  class="overlay"
  class:host
  on:click|self={() => closable && dispatch('close')}
  role="presentation"
>
  <div class="modal" style={width ? `width:${width}` : ''} role="dialog" aria-modal="true">
    {#if title}
      <div class="head">
        <h3>{title}</h3>
        {#if closable}
          <button class="x" on:click={() => dispatch('close')} aria-label="Закрыть">
            <Icon name="x" size={18} />
          </button>
        {/if}
      </div>
    {/if}
    <div class="body">
      <slot />
    </div>
    {#if $$slots.actions}
      <div class="actions">
        <slot name="actions" />
      </div>
    {/if}
  </div>
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    background: var(--overlay);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: var(--z-modal);
    padding: var(--space-4);
    animation: fade-in 0.15s ease-out;
  }
  .overlay.host {
    z-index: var(--z-modalhost);
  }
  @keyframes fade-in {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }
  .modal {
    min-width: min(320px, 94vw);
    max-width: min(94vw, 720px);
    max-height: 85vh;
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-3);
    padding: var(--space-4);
    animation: modal-in 0.15s ease-out;
  }
  @keyframes modal-in {
    from {
      opacity: 0;
      transform: translateY(8px) scale(0.98);
    }
    to {
      opacity: 1;
      transform: none;
    }
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }
  .head h3 {
    margin: 0;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .x {
    border: none;
    background: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0.3rem;
    display: inline-flex;
    border-radius: var(--radius-xs);
  }
  .x:hover {
    color: var(--text-primary);
    background: var(--bg-secondary);
  }
  .body {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    overflow: auto;
    min-height: 0;
  }
  .actions {
    display: flex;
    gap: var(--space-2);
    justify-content: flex-end;
  }
</style>
