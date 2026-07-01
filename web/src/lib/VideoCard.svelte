<script lang="ts">
  import Icon from './Icon.svelte';

  // A video preview tile: a frame poster (2/3-runtime) with the title beneath.
  export let id: string;
  export let title: string;
  export let year: number | undefined = undefined;
  export let hasPoster = true;

  let failed = false;
</script>

<a class="card" href={'#/video/movies/' + id}>
  <div class="thumb">
    {#if hasPoster && !failed}
      <img src={`/api/v1/covers/${id}?size=512`} alt="" loading="lazy" on:error={() => (failed = true)} />
    {:else}
      <div class="placeholder"><Icon name="film" size={28} /></div>
    {/if}
  </div>
  <div class="title">{title}{#if year} ({year}){/if}</div>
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
