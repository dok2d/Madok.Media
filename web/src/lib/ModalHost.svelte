<script lang="ts">
  import { dialog } from './modal';

  function close(value: boolean | string | null) {
    const d = $dialog;
    $dialog = null;
    d?.resolve(value);
  }
  function ok() {
    close($dialog?.kind === 'prompt' ? ($dialog?.inputValue ?? '') : true);
  }
  function cancel() {
    close($dialog?.kind === 'prompt' ? null : false);
  }
  function onKey(e: KeyboardEvent) {
    if (!$dialog) return;
    if (e.key === 'Escape') cancel();
    else if (e.key === 'Enter' && $dialog.kind !== 'prompt') ok();
  }
</script>

<svelte:window on:keydown={onKey} />

{#if $dialog}
  <div class="overlay" on:click|self={cancel} role="presentation">
    <div class="modal card" role="dialog" aria-modal="true">
      <p class="msg">{$dialog.message}</p>
      {#if $dialog.kind === 'prompt'}
        <!-- svelte-ignore a11y-autofocus -->
        <input bind:value={$dialog.inputValue} autofocus on:keydown={(e) => e.key === 'Enter' && ok()} />
      {/if}
      <div class="actions">
        {#if $dialog.cancelLabel}
          <button on:click={cancel}>{$dialog.cancelLabel}</button>
        {/if}
        <button class="primary" class:danger={$dialog.danger} on:click={ok}>{$dialog.okLabel}</button>
      </div>
    </div>
  </div>
{/if}

<style>
  .overlay {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.5);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 200;
  }
  .modal {
    min-width: 320px;
    max-width: 90vw;
    padding: 1.25rem;
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
  }
  .msg {
    white-space: pre-line;
    margin: 0;
  }
  input {
    padding: 0.45rem;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    justify-content: flex-end;
  }
  .danger {
    background: var(--danger);
  }
</style>
