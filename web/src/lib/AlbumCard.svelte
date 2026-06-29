<script lang="ts">
  import type { ArtistRef } from '../api/types';
  import ArtistLinks from './ArtistLinks.svelte';

  // Album tile: the cover fills the cell background; the title/artist sit on a
  // subtle gradient so they stay readable over any artwork.
  export let id: string;
  export let title: string;
  export let artistId: string | undefined = undefined;
  export let artistName: string | undefined = undefined;
  export let artists: ArtistRef[] | undefined = undefined;

  $: names = artists && artists.length ? artists.map((a) => a.name).join(', ') : (artistName ?? '');
</script>

<div class="album">
  <a class="art" href={'#/music/albums/' + id} style={`background-image:url('/api/v1/covers/${id}?size=512')`}>
    <div class="overlay">
      <span class="title">{title}</span>
      {#if names}<span class="artist">{names}</span>{/if}
    </div>
  </a>
  {#if names}
    <span class="below"><ArtistLinks {artists} {artistId} {artistName} muted /></span>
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
  .overlay {
    position: absolute;
    inset: auto 0 0 0;
    padding: 0.5rem 0.6rem;
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    background: linear-gradient(transparent, rgba(0, 0, 0, 0.75));
    color: #fff;
  }
  .title {
    font-weight: 600;
    font-size: 0.92rem;
    line-height: 1.2;
    text-shadow: 0 1px 3px rgba(0, 0, 0, 0.6);
    overflow: hidden;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
  }
  .artist {
    font-size: 0.78rem;
    opacity: 0.85;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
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
