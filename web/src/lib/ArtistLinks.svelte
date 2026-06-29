<script lang="ts">
  import type { ArtistRef } from '../api/types';

  // Renders one or several artists as links, separated by ", ". Falls back to the
  // single artist_id/artist_name when the multi-artist list isn't present.
  export let artists: ArtistRef[] | undefined = undefined;
  export let artistId: string | undefined = undefined;
  export let artistName: string | undefined = undefined;
  export let muted = false;

  $: list =
    artists && artists.length
      ? artists
      : artistName
        ? [{ id: artistId ?? '', name: artistName }]
        : [];
</script>

{#each list as a, i}{#if i > 0}<span class:muted>, </span>{/if}{#if a.id}<a
      class:muted
      href={'#/music/artists/' + a.id}>{a.name}</a
    >{:else}<span class:muted>{a.name}</span>{/if}{/each}

<style>
  a {
    color: inherit;
    text-decoration: none;
  }
  a:hover {
    text-decoration: underline;
    color: var(--accent);
  }
  .muted {
    color: var(--text-secondary);
  }
</style>
