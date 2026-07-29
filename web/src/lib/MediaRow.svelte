<script lang="ts">
  import type { MediaNode } from '../api/types';
  import Section from './Section.svelte';
  import Card from './Card.svelte';
  import { nodeCover, nodeHref, nodePlaceholder, playAudioLeaf } from './medianode';
  import WatchLaterBtn from './WatchLaterBtn.svelte';
  import ResumeRemoveBtn from './ResumeRemoveBtn.svelte';

  function wlKindOf(n: MediaNode): 'item' | 'container' | null {
    if (n.kind === 'leaf' && n.media === 'video' && n.id) return 'item';
    if (n.kind === 'group' && n.target === 'container' && n.id) return 'container';
    return null;
  }

  // A home-page preview row of unified nodes. Same dispatch as MediaGrid: video
  // nodes navigate, audio leaves play into the queue. Used by both domain homes.
  export let title: string;
  export let nodes: MediaNode[] = [];
  export let href: string | undefined = undefined; // optional "see all" target on the heading
  // «Продолжить просмотр»: показать кнопку «убрать» и звать наверх при удалении.
  export let removable = false;
  export let onRemove: (n: MediaNode) => void = () => {};
</script>

<Section {title} {href}>
  {#each nodes as n (n.kind + ':' + (n.id ?? n.title))}
    <div class="cell">
      <Card
        title={n.title}
        subtitle={n.subtitle || (n.kind === 'group' && n.count ? `${n.count}` : undefined)}
        cover={nodeCover(n)}
        placeholder={nodePlaceholder(n)}
        year={n.year}
        href={nodeHref(n)}
        onClick={nodeHref(n) ? undefined : () => n.media === 'audio' && playAudioLeaf(nodes, n)}
      />
      {#if removable && n.id}
        <ResumeRemoveBtn id={n.id} on:removed={() => onRemove(n)} />
      {:else if wlKindOf(n)}
        <WatchLaterBtn kind={wlKindOf(n) ?? 'item'} id={n.id ?? ''} />
      {/if}
    </div>
  {/each}
</Section>

<style>
  .cell {
    width: var(--tile);
    flex: 0 0 auto;
    position: relative;
  }
</style>
