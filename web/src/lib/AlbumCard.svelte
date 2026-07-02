<script lang="ts">
  import { coverPlaceholder } from './coverFallback';
  import type { ArtistRef } from '../api/types';
  import ArtistLinks from './ArtistLinks.svelte';

  // Album tile: the cover fills the cell background; the title/artist sit on a
  // subtle gradient so they stay readable over any artwork.
  export let id: string;
  export let title: string;
  export let artistId: string | undefined = undefined;
  export let artistName: string | undefined = undefined;
  export let artists: ArtistRef[] | undefined = undefined;
  export let year: number | undefined = undefined;

  $: names = artists && artists.length ? artists.map((a) => a.name).join(', ') : (artistName ?? '');
</script>

<div class="album">
  <a class="art" href={'#/music/albums/' + id} style={`background-image:url('/api/v1/covers/${id}?size=512'), url('${coverPlaceholder('music')}')`}>
    {#if year}<span class="ybadge">{year}</span>{/if}
    <div class="overlay">
      <span class="title">{title}</span>
    </div>
  </a>
  {#if names}
    <span class="below">
      <ArtistLinks {artists} {artistId} {artistName} muted />
    </span>
  {/if}
</div>

<style>
  .album {
    min-width: 0;
  }
  .art {
    display: block;
    position: relative;
    aspect-ratio: 1 / 1;
    border-radius: 8px;
    overflow: hidden;
    background-size: cover;
    background-position: center;
    background-color: var(--bg-secondary);
    text-decoration: none;
  }
  /* Year lives ON the cover (top-right pill) — the cell never grows for it. */
  .ybadge {
    position: absolute;
    top: 0.4rem;
    right: 0.4rem;
    padding: 0.1rem 0.45rem;
    border-radius: var(--radius-pill);
    background: rgba(0, 0, 0, 0.55);
    color: #fff;
    font-size: var(--fs-xs);
    font-variant-numeric: tabular-nums;
    text-shadow: none;
    backdrop-filter: blur(2px);
  }
  .overlay {
    position: absolute;
    inset: auto 0 0 0;
    padding: 0.5rem 0.6rem;
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    background: linear-gradient(transparent, rgba(0, 0, 0, 0.45) 35%, var(--scrim));
    color: #fff;
  }
  .title {
    font-weight: var(--weight-semibold);
    font-size: var(--fs-sm);
    line-height: var(--leading-tight);
    text-shadow: 0 1px 4px rgba(0, 0, 0, 0.8);
    overflow: hidden;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
  }
  .below {
    display: block;
    margin-top: 0.3rem;
    font-size: 0.8rem;
    color: var(--text-secondary);
    text-decoration: none;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .below:hover {
    color: var(--accent);
  }
</style>
