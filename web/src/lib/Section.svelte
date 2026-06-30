<script lang="ts">
  export let title: string;
  export let empty = false;
  export let emptyText = 'Здесь пока ничего нет.';
  export let href: string | undefined = undefined;
</script>

<section class="section">
  {#if href}
    <h2><a class="hlink" {href}>{title}</a></h2>
  {:else}
    <h2>{title}</h2>
  {/if}
  {#if empty}
    <p class="muted">{emptyText}</p>
  {:else}
    <div class="row">
      <slot />
    </div>
  {/if}
</section>

<style>
  .section {
    margin-bottom: 1.5rem;
  }
  h2 {
    font-size: 1.1rem;
    margin: 0 0 0.6rem;
  }
  .hlink {
    color: inherit;
    text-decoration: none;
  }
  .hlink:hover {
    color: var(--accent);
  }
  .row {
    display: flex;
    gap: 1rem;
    overflow-x: auto;
    padding-bottom: 0.5rem;
  }
  .muted {
    color: var(--text-secondary);
  }
</style>
