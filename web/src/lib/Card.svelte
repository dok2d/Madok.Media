<script lang="ts">
  export let title: string;
  export let subtitle: string | undefined = undefined;
  export let href: string | undefined = undefined;
  export let cover: string | undefined = undefined;
  export let onClick: (() => void) | undefined = undefined;
  export let placeholder = '♪'; // icon shown when there's no cover (e.g. 🎬 for video)

  // Fall back to the placeholder if the cover 404s (e.g. a video item whose
  // poster wasn't generated) instead of showing a broken-image icon.
  let broken = false;
  $: if (cover) broken = false; // reset when the cover changes
</script>

<svelte:element
  this={href ? 'a' : 'button'}
  {href}
  class="card-item"
  on:click={() => onClick?.()}
  role={href ? undefined : 'button'}
>
  <div class="cover">
    {#if cover && !broken}
      <img src={cover} alt="" loading="lazy" on:error={() => (broken = true)} />
    {:else}
      <div class="placeholder">{placeholder}</div>
    {/if}
  </div>
  <div class="title" {title}>{title}</div>
  {#if subtitle}<div class="subtitle" title={subtitle}>{subtitle}</div>{/if}
</svelte:element>

<style>
  .card-item {
    display: block;
    width: 160px;
    flex: 0 0 auto;
    text-align: left;
    background: none;
    border: none;
    padding: 0;
    color: var(--text-primary);
    cursor: pointer;
  }
  .cover {
    width: 160px;
    height: 160px;
    border-radius: 8px;
    overflow: hidden;
    background: var(--bg-secondary);
  }
  .cover img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .placeholder {
    width: 100%;
    height: 100%;
    display: grid;
    place-items: center;
    font-size: 2rem;
    color: var(--text-secondary);
  }
  .title {
    margin-top: 0.4rem;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .subtitle {
    color: var(--text-secondary);
    font-size: 0.85rem;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>
