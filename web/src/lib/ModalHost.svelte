<script lang="ts">
  import { dialog } from './modal';
  import Modal from './Modal.svelte';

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
    if (e.key === 'Enter' && $dialog.kind !== 'prompt') ok();
  }
</script>

<svelte:window on:keydown={onKey} />

{#if $dialog}
  <Modal host on:close={cancel}>
    <p class="msg">{$dialog.message}</p>
    {#if $dialog.kind === 'prompt'}
      <!-- svelte-ignore a11y-autofocus -->
      <input bind:value={$dialog.inputValue} autofocus on:keydown={(e) => e.key === 'Enter' && ok()} />
    {/if}
    <svelte:fragment slot="actions">
      {#if $dialog.cancelLabel}
        <button on:click={cancel}>{$dialog.cancelLabel}</button>
      {/if}
      <button class="primary" class:danger={$dialog.danger} on:click={ok}>{$dialog.okLabel}</button>
    </svelte:fragment>
  </Modal>
{/if}

<style>
  .msg {
    white-space: pre-line;
    margin: 0;
    min-width: min(280px, 80vw);
  }
  .primary.danger {
    background: var(--danger);
    border-color: var(--danger);
  }
  .primary.danger:hover {
    filter: brightness(0.92);
  }
</style>
