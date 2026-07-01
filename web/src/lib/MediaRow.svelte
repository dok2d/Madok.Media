<script lang="ts">
  import type { MediaNode } from '../api/types';
  import Section from './Section.svelte';
  import Card from './Card.svelte';
  import { nodeCover, nodeHref, nodePlaceholder, playAudioLeaf } from './medianode';

  // A home-page preview row of unified nodes. Same dispatch as MediaGrid: video
  // nodes navigate, audio leaves play into the queue. Used by both domain homes.
  export let title: string;
  export let nodes: MediaNode[] = [];
  export let href: string | undefined = undefined; // optional "see all" target on the heading
</script>

<Section {title} {href}>
  {#each nodes as n (n.kind + ':' + (n.id ?? n.title))}
    <div class="cell">
      <Card
        title={n.title}
        subtitle={n.subtitle || (n.kind === 'group' && n.count ? `${n.count}` : undefined)}
        cover={nodeCover(n)}
        placeholder={nodePlaceholder(n)}
        href={nodeHref(n)}
        onClick={nodeHref(n) ? undefined : () => n.media === 'audio' && playAudioLeaf(nodes, n)}
      />
    </div>
  {/each}
</Section>

<style>
  .cell {
    width: var(--tile);
    flex: 0 0 auto;
  }
</style>
