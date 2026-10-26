<script lang="ts">
  // Длинный текст (описание фильма/сериала): свёрнут до `lines` строк, кнопка
  // «Ещё» появляется только если текст реально не помещается.
  import { onMount, tick } from 'svelte';

  export let text: string;
  export let lines = 3;

  let el: HTMLParagraphElement;
  let open = false;
  let overflows = false;

  async function measure() {
    await tick();
    if (!el || open) return;
    overflows = el.scrollHeight > el.clientHeight + 1;
  }

  onMount(() => {
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  });
  $: text, measure();
</script>

<div class="exp">
  <p bind:this={el} class:clamped={!open} style={`--lines:${lines}`}>{text}</p>
  {#if overflows || open}
    <button class="more" on:click={() => (open = !open)} aria-expanded={open}>
      {open ? 'Свернуть' : 'Ещё'}
    </button>
  {/if}
</div>

<style>
  .exp {
    max-width: 64ch;
    margin: 0 0 var(--space-2);
  }
  p {
    margin: 0;
    font-size: var(--fs-sm);
    color: var(--text-secondary);
    white-space: pre-line;
  }
  .clamped {
    display: -webkit-box;
    -webkit-line-clamp: var(--lines);
    line-clamp: var(--lines);
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .more {
    margin-top: 0.25rem;
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font-size: var(--fs-sm);
    cursor: pointer;
  }
  .more:hover {
    text-decoration: underline;
  }
</style>
