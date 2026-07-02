<script lang="ts">
  // Universal breadcrumb bar. Replaces the three hand-rolled ".crumbs" copies
  // (video item / episode / container) and the ad-hoc "← Назад" links: one
  // markup, one style, one truncation behavior everywhere.
  //
  //   <Crumbs items={[{ title: 'Админка', href: '#/admin' }]} current="Инвайты" />
  //   <Crumbs {items} current={item.title}>…right-aligned actions…</Crumbs>
  import Icon from './Icon.svelte';

  // Items link via href, or — for state-driven navigation like the section
  // drill-down — via onClick (rendered as a button styled like a link).
  export let items: { title: string; href?: string; onClick?: () => void }[] = [];
  export let current = '';
</script>

<nav class="crumbs" aria-label="Навигация">
  {#each items as c, i (i)}
    {#if i > 0}<span class="sep"><Icon name="chevron-right" size={12} /></span>{/if}
    {#if c.href}
      <a href={c.href}>{c.title}</a>
    {:else if c.onClick}
      <button class="linkish" on:click={c.onClick}>{c.title}</button>
    {:else}
      <span class="mid">{c.title}</span>
    {/if}
  {/each}
  {#if current}
    {#if items.length}<span class="sep"><Icon name="chevron-right" size={12} /></span>{/if}
    <span class="cur" title={current}>{current}</span>
  {/if}
  {#if $$slots.default}
    <span class="actions"><slot /></span>
  {/if}
</nav>

<style>
  .crumbs {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.35rem;
    margin-bottom: var(--space-3);
    min-width: 0;
    font-size: var(--fs-sm);
  }
  .crumbs a,
  .linkish,
  .mid {
    color: var(--text-secondary);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 28ch;
  }
  .linkish {
    background: none;
    border: none;
    padding: 0;
    font: inherit;
    cursor: pointer;
  }
  .crumbs a:hover,
  .linkish:hover {
    color: var(--accent);
  }
  .sep {
    color: var(--text-secondary);
    display: inline-flex;
    opacity: 0.7;
  }
  .cur {
    font-weight: var(--weight-semibold);
    color: var(--text-primary);
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .actions {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    flex-wrap: wrap;
  }
</style>
