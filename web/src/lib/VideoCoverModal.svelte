<script lang="ts">
  // Выбор обложки видеофайла: кадры из четырёх точек хронометража (клик —
  // сделать обложкой) плюс секция «своя обложка» (файл / буфер / drag&drop
  // через ImagePickModal). Требует прав администратора (эндпоинты admin).
  import { createEventDispatcher, onMount } from 'svelte';
  import { api } from '../api/client';
  import ImagePickModal from './ImagePickModal.svelte';
  import { normalizeImage } from './imageFile';

  export let itemId: string;

  const dispatch = createEventDispatcher<{ done: void; close: void }>();

  // Доли хронометража (пользовательские): 1/5, 1/4, 1/3, 3/4.
  const FRAMES = [
    { at: 0.2, label: '1/5' },
    { at: 0.25, label: '1/4' },
    { at: 0.33, label: '1/3' },
    { at: 0.75, label: '3/4' },
  ];
  // Cache-buster общий для превью — чтобы перезагрузить их разом при нужде.
  const bust = Date.now();
  function frameSrc(at: number): string {
    return `/api/v1/admin/items/${itemId}/frame?at=${at}&v=${bust}`;
  }

  let busy = false;
  let error = '';
  let pickOpen = false;

  async function chooseFrame(at: number) {
    if (busy) return;
    busy = true;
    error = '';
    try {
      await api.post(`/admin/items/${itemId}/cover/frame`, { at });
      dispatch('done');
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  async function uploadOwn(file: File) {
    busy = true;
    error = '';
    try {
      const norm = await normalizeImage(file);
      const fd = new FormData();
      fd.append('cover', norm);
      const res = await fetch(`/api/v1/admin/items/${itemId}/cover`, {
        method: 'POST',
        credentials: 'include',
        body: fd,
      });
      if (!res.ok) throw new Error('upload failed');
      dispatch('done');
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  onMount(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !pickOpen) dispatch('close');
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  });
</script>

<div class="scrim" role="presentation" on:click={(e) => e.target === e.currentTarget && dispatch('close')}>
  <div class="dlg" role="dialog" aria-label="Выбор обложки">
    <h3>Обложка видео</h3>
    {#if error}<p class="err">{error}</p>{/if}

    <h4>Кадр из видео</h4>
    <div class="frames" class:busy>
      {#each FRAMES as f (f.at)}
        <button class="frame" on:click={() => chooseFrame(f.at)} disabled={busy} title={`Кадр на ${f.label} хронометража`}>
          <img src={frameSrc(f.at)} alt={`Кадр ${f.label}`} loading="lazy" />
          <span class="flabel">{f.label}</span>
        </button>
      {/each}
    </div>

    <h4>Своя обложка</h4>
    <button class="ownbtn" on:click={() => (pickOpen = true)} disabled={busy}>
      Загрузить своё изображение (файл, буфер или перетаскивание)…
    </button>

    <div class="foot">
      <button on:click={() => dispatch('close')}>Закрыть</button>
    </div>
  </div>
</div>

{#if pickOpen}
  <ImagePickModal
    title="Своя обложка видео"
    on:close={() => (pickOpen = false)}
    on:pick={(e) => {
      pickOpen = false;
      void uploadOwn(e.detail);
    }}
  />
{/if}

<style>
  .scrim {
    position: fixed;
    inset: 0;
    z-index: var(--z-modal);
    background: var(--scrim);
    display: grid;
    place-items: center;
    padding: 1rem;
  }
  .dlg {
    width: min(94vw, 560px);
    max-height: 90vh;
    overflow-y: auto;
    background: var(--bg-primary);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 1rem 1.2rem;
  }
  .dlg h3 {
    margin-top: 0;
  }
  .dlg h4 {
    margin: 0.9rem 0 0.5rem;
    font-size: var(--fs-sm);
    color: var(--text-secondary);
  }
  .frames {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 0.6rem;
  }
  .frames.busy {
    opacity: 0.6;
    pointer-events: none;
  }
  .frame {
    position: relative;
    padding: 0;
    border: 2px solid transparent;
    border-radius: var(--radius-md);
    overflow: hidden;
    background: var(--bg-secondary);
    cursor: pointer;
    aspect-ratio: 16 / 9;
  }
  .frame img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  .frame:hover {
    border-color: var(--accent);
  }
  .flabel {
    position: absolute;
    left: 0.35rem;
    bottom: 0.35rem;
    padding: 0.08rem 0.45rem;
    border-radius: var(--radius-pill);
    background: rgba(0, 0, 0, 0.6);
    color: #fff;
    font-size: 0.75rem;
    font-variant-numeric: tabular-nums;
  }
  .ownbtn {
    width: 100%;
    padding: 0.7rem;
    border: 2px dashed var(--border);
    border-radius: var(--radius-md);
    background: none;
    color: var(--text-secondary);
    cursor: pointer;
  }
  .ownbtn:hover {
    border-color: var(--accent);
    color: var(--text-primary);
  }
  .foot {
    display: flex;
    justify-content: flex-end;
    margin-top: 1rem;
  }
</style>
