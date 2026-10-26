<script lang="ts">
  import type { MediaNode } from '../api/types';
  import Icon from './Icon.svelte';
  import { nodeCover, nodeHref, isDrillGroup, playAudioLeaf } from './medianode';
  import WatchLaterBtn from './WatchLaterBtn.svelte';
  import ResumeRemoveBtn from './ResumeRemoveBtn.svelte';

  // «Смотреть позже» works for movie leaves and series containers.
  function wlKindOf(n: MediaNode): 'item' | 'container' | null {
    if (n.kind === 'leaf' && n.media === 'video' && n.id) return 'item';
    if (n.kind === 'group' && n.target === 'container' && n.id) return 'container';
    return null;
  }

  // Unified renderer for any section/container level, regardless of domain.
  // groups (drill-in) render before leaves (play/open). The chosen display mode
  // applies to both, so a music section honours display_type exactly like video.
  export let groups: MediaNode[] = [];
  export let leaves: MediaNode[] = [];
  export let display: string = 'grid'; // grid | tiles | table_preview | list
  // Called when an audio folder group is activated (caller owns drill state).
  export let onDrill: (n: MediaNode) => void = () => {};
  // Selection mode (admin franchise grouping): video leaves toggle instead of
  // navigating; everything else is inert.
  export let selectable = false;
  export let selected: Set<string> = new Set();
  export let onToggleSelect: (n: MediaNode) => void = () => {};
  // «Продолжить просмотр»: кнопка «убрать» на плитке + колбэк при удалении.
  export let removable = false;
  export let onRemove: (n: MediaNode) => void = () => {};

  $: entries = [...groups, ...leaves];

  function href(n: MediaNode): string | undefined {
    if (selectable) return undefined; // selection mode: clicks toggle, not navigate
    return nodeHref(n);
  }
  function activate(n: MediaNode): void {
    if (selectable) {
      if (n.kind === 'leaf' && n.media === 'video' && n.id) onToggleSelect(n);
      return;
    }
    if (n.kind === 'group' && isDrillGroup(n)) onDrill(n);
    else if (n.kind === 'leaf' && n.media === 'audio') playAudioLeaf(leaves, n);
  }
  function selectableCell(n: MediaNode): boolean {
    return selectable && n.kind === 'leaf' && n.media === 'video' && !!n.id;
  }
  function caption(n: MediaNode): string {
    return n.title; // year rides as a badge on the art, like album cards
  }
  function hideBroken(e: Event) {
    (e.currentTarget as HTMLImageElement).style.visibility = 'hidden';
  }
</script>

{#if entries.length === 0}
  <p class="muted">Здесь пока ничего нет.</p>
{:else if display === 'table_preview'}
  <table class="tbl">
    <tbody>
      {#each entries as n (n.kind + ':' + (n.id ?? n.title))}
        <tr>
          <td class="thumb">
            <svelte:element
              this={href(n) ? 'a' : 'button'}
              role={href(n) ? undefined : 'button'}
              href={href(n)}
              on:click={() => !href(n) && activate(n)}
            >
              {#if nodeCover(n)}<img src={nodeCover(n, 512, true)} alt="" loading="lazy" on:error={hideBroken} />{/if}
            </svelte:element>
          </td>
          <td>
            <svelte:element this={href(n) ? 'a' : 'button'} role={href(n) ? undefined : 'button'} class="lbl" href={href(n)} on:click={() => !href(n) && activate(n)}>
              {#if n.kind === 'group'}<Icon name="folder" size={14} /> {/if}{caption(n)}
            </svelte:element>
            {#if n.subtitle || n.count}<span class="sub"> · {n.subtitle || `${n.count}`}</span>{/if}
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
{:else if display === 'list'}
  <ul class="list">
    {#each entries as n (n.kind + ':' + (n.id ?? n.title))}
      <li>
        <svelte:element this={href(n) ? 'a' : 'button'} role={href(n) ? undefined : 'button'} class="lbl" href={href(n)} on:click={() => !href(n) && activate(n)}>
          {#if n.kind === 'group'}<Icon name="folder" size={14} /> {/if}{caption(n)}
        </svelte:element>
        {#if n.subtitle || n.count}<span class="sub"> · {n.subtitle || `${n.count}`}</span>{/if}
      </li>
    {/each}
  </ul>
{:else}
  <!-- grid (posters) / tiles (16:9) -->
  <div class="grid" class:posters={display !== 'tiles'} class:tiles={display === 'tiles'}>
    {#each entries as n (n.kind + ':' + (n.id ?? n.title))}
      <svelte:element
        this={href(n) ? 'a' : 'button'}
        role={href(n) ? undefined : 'button'}
        class="poster"
        href={href(n)}
        on:click={() => !href(n) && activate(n)}
      >
        <div class="art" class:wide={display === 'tiles'} class:picked={selectableCell(n) && selected.has(n.id ?? '')}>
          {#if nodeCover(n)}<img src={nodeCover(n, 512, display === 'tiles')} alt="" loading="lazy" on:error={hideBroken} />{/if}
          {#if n.kind === 'group'}<span class="badge"><Icon name="folder" size={14} /></span>{/if}
          {#if n.year}<span class="ybadge">{n.year}</span>{/if}
          {#if removable && n.id}
            <ResumeRemoveBtn id={n.id} on:removed={() => onRemove(n)} />
          {:else if !selectable && wlKindOf(n)}
            <WatchLaterBtn kind={wlKindOf(n) ?? 'item'} id={n.id ?? ''} />
          {/if}
          {#if selectableCell(n)}
            <span class="pick" class:on={selected.has(n.id ?? '')}>
              {#if selected.has(n.id ?? '')}<Icon name="check" size={14} />{/if}
            </span>
          {/if}
        </div>
        <span class="cap">{caption(n)}</span>
        {#if n.subtitle || n.count}<span class="capsub">{n.subtitle || `${n.count}`}</span>{/if}
      </svelte:element>
    {/each}
  </div>
{/if}

<style>
  .muted {
    color: var(--text-secondary);
  }
  .grid {
    display: grid;
    gap: 1rem;
    margin-bottom: 1rem;
  }
  .posters {
    grid-template-columns: repeat(auto-fill, minmax(var(--tile), 1fr));
  }
  .tiles {
    grid-template-columns: repeat(auto-fill, minmax(var(--tile-wide), 1fr));
  }
  .poster {
    display: block;
    color: inherit;
    text-decoration: none;
    border: none;
    background: none;
    padding: 0;
    text-align: left;
    cursor: pointer;
    font: inherit;
  }
  .poster .art {
    aspect-ratio: 2 / 3;
    border-radius: var(--radius-md);
    background-color: var(--bg-secondary);
    position: relative;
    overflow: hidden;
  }
  .poster .art img {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .poster .art.wide {
    aspect-ratio: 16 / 9;
  }
  /* Year pill, same style as album cards; bottom-left so the bookmark (top
     right) and folder badge (top left) keep their corners. */
  .poster .ybadge {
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
  .poster .badge {
    position: absolute;
    top: 0.4rem;
    left: 0.4rem;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0.25rem;
    border-radius: var(--radius-xs);
    background: var(--overlay);
    color: #fff;
  }
  .poster .cap {
    display: block;
    margin-top: 0.35rem;
    font-size: 0.9rem;
    line-height: 1.2;
  }
  .poster .capsub {
    display: block;
    font-size: 0.8rem;
    color: var(--text-secondary);
  }
  .poster:hover .cap {
    color: var(--accent);
  }
  .list {
    list-style: none;
    padding: 0;
  }
  .list li {
    padding: 0.4rem 0;
    border-bottom: 1px solid var(--border);
  }
  .lbl {
    color: inherit;
    text-decoration: none;
    border: none;
    background: none;
    padding: 0;
    cursor: pointer;
    font: inherit;
  }
  .lbl:hover {
    color: var(--accent);
  }
  .sub {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
  .tbl {
    width: 100%;
    border-collapse: collapse;
  }
  .tbl td {
    padding: 0.4rem 0.5rem;
    border-bottom: 1px solid var(--border);
    vertical-align: middle;
  }
  .tbl .thumb {
    width: 140px;
  }
  .tbl .thumb a,
  .tbl .thumb button {
    border: none;
    background: none;
    padding: 0;
    cursor: pointer;
    display: block;
  }
  .tbl .thumb img {
    width: 140px;
    aspect-ratio: 16 / 9;
    object-fit: cover;
    border-radius: 6px;
    display: block;
  }
  .art.picked {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .pick {
    position: absolute;
    top: 0.4rem;
    right: 0.4rem;
    width: 26px;
    height: 26px;
    border-radius: var(--radius-pill);
    border: 2px solid #fff;
    background: var(--overlay);
    color: #fff;
    display: grid;
    place-items: center;
  }
  .pick.on {
    background: var(--accent);
    border-color: var(--accent);
  }
</style>
