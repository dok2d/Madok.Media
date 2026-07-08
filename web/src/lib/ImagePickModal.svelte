<script lang="ts">
  // Image source picker: one dialog for every cover/poster/avatar upload.
  // Offers the three ways users expect — file dialog, drag&drop, Ctrl+V —
  // and normalizes exotic formats (VP8X WebP, AVIF) to JPEG in the browser
  // before handing the file to the caller.
  import { createEventDispatcher, onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import { normalizeImage } from './imageFile';

  export let title = 'Загрузка изображения';

  const dispatch = createEventDispatcher<{ pick: File; close: void }>();
  let fileInput: HTMLInputElement;
  let dragOver = false;
  let busy = false;
  let error = '';

  async function take(file: File | null | undefined) {
    if (!file || busy) return;
    if (file.type && !file.type.startsWith('image/')) {
      error = 'Это не изображение.';
      return;
    }
    busy = true;
    try {
      dispatch('pick', await normalizeImage(file));
    } finally {
      busy = false;
    }
  }

  function onDrop(e: DragEvent) {
    dragOver = false;
    void take(e.dataTransfer?.files?.[0]);
  }
  function onPaste(e: ClipboardEvent) {
    for (const item of e.clipboardData?.items ?? []) {
      if (item.kind === 'file' && item.type.startsWith('image/')) {
        e.preventDefault();
        void take(item.getAsFile());
        return;
      }
    }
    error = 'В буфере обмена нет изображения.';
  }

  onMount(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        dispatch('close');
      }
    };
    window.addEventListener('paste', onPaste, true);
    window.addEventListener('keydown', onKey, true);
    return () => {
      window.removeEventListener('paste', onPaste, true);
      window.removeEventListener('keydown', onKey, true);
    };
  });
</script>

<div class="scrim" role="presentation" on:click={(e) => e.target === e.currentTarget && dispatch('close')}>
  <div class="dlg" role="dialog" aria-label={title}>
    <h3>{title}</h3>
    <div
      class="drop"
      class:over={dragOver}
      role="button"
      tabindex="0"
      on:click={() => fileInput.click()}
      on:keydown={(e) => e.key === 'Enter' && fileInput.click()}
      on:dragover|preventDefault={() => (dragOver = true)}
      on:dragleave={() => (dragOver = false)}
      on:drop|preventDefault={onDrop}
    >
      <Icon name="plus" size={22} />
      <span class="main">{busy ? 'Обработка…' : 'Перетащите картинку сюда'}</span>
      <span class="alt">или нажмите, чтобы выбрать файл</span>
      <span class="alt">или вставьте из буфера — Ctrl+V</span>
    </div>
    {#if error}<p class="err">{error}</p>{/if}
    <div class="foot">
      <button on:click={() => dispatch('close')}>Отмена</button>
    </div>
    <input
      type="file"
      accept="image/*,.webp,.avif"
      bind:this={fileInput}
      style="display:none"
      on:change={(e) => void take(e.currentTarget.files?.[0])}
    />
  </div>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    z-index: var(--z-modal);
    background: rgba(0, 0, 0, 0.5);
    display: grid;
    place-items: center;
  }
  .dlg {
    width: min(92vw, 440px);
    background: var(--bg-primary);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 1rem 1.2rem;
    box-shadow: 0 12px 40px rgba(0, 0, 0, 0.45);
  }
  h3 {
    margin: 0 0 0.8rem;
    font-size: 1.05rem;
  }
  .drop {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.3rem;
    padding: 1.6rem 1rem;
    border: 2px dashed var(--border);
    border-radius: var(--radius-md);
    color: var(--text-secondary);
    cursor: pointer;
    text-align: center;
  }
  .drop:hover,
  .drop.over {
    border-color: var(--accent);
    color: var(--text-primary);
  }
  .drop .main {
    font-weight: 600;
    color: var(--text-primary);
  }
  .drop .alt {
    font-size: 0.85rem;
  }
  .err {
    color: var(--danger);
    margin: 0.6rem 0 0;
    font-size: 0.9rem;
  }
  .foot {
    display: flex;
    justify-content: flex-end;
    margin-top: 0.9rem;
  }
  .foot button {
    padding: 0.35rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-pill);
    background: var(--bg-secondary);
    color: var(--text-primary);
    cursor: pointer;
  }
</style>
