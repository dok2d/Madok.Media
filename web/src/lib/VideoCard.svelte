<script lang="ts">
  import Icon from './Icon.svelte';

  // A video preview tile: a frame poster (2/3-runtime) with the title beneath.
  export let id: string;
  export let title: string;
  export let year: number | undefined = undefined;
  let failed = false;
</script>

<a class="card" href={'#/video/movies/' + id}>
  <div class="thumb">
    {#if !failed}
      <img src={`/api/v1/covers/${id}?size=512&variant=wide`} alt="" loading="lazy" on:error={() => (failed = true)} />
    {:else}
      <div class="placeholder"><Icon name="film" size={28} /></div>
    {/if}
    {#if year}<span class="ybadge">{year}</span>{/if}
  </div>
  <div class="title">{title}</div>
</a>

<style>
  .card {
    display: block;
    color: inherit;
    text-decoration: none;
  }
  .thumb {
    aspect-ratio: 16 / 9;
    background: var(--bg-secondary);
    border-radius: 6px;
    overflow: hidden;
    display: flex;
    align-items: center;
    justify-content: center;
    position: relative;
  }
  .ybadge {
    position: absolute;
    left: 0.4rem;
    bottom: 0.4rem;
    padding: 0.1rem 0.45rem;
    border-radius: var(--radius-pill);
    background: rgba(0, 0, 0, 0.55);
    color: #fff;
    font-size: var(--fs-xs);
    font-variant-numeric: tabular-nums;
    backdrop-filter: blur(2px);
  }
  .thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .placeholder {
    color: var(--text-secondary);
  }
  .title {
    margin-top: 0.35rem;
    font-size: 0.9rem;
    line-height: 1.2;
  }
  .card:hover .title {
    color: var(--accent);
  }
</style>
