<script lang="ts">
  // A handful of softly falling/floating glyphs over the whole app. Light on
  // purpose: 14 elements, pure CSS animation, pointer-events none, hidden for
  // prefers-reduced-motion users.
  import { seasonGlyphs, type Season } from './seasonal';

  export let season: Exclude<Season, null>;

  const COUNT = 14;
  // Deterministic-ish spread so the layer doesn't reshuffle on re-render.
  const items = Array.from({ length: COUNT }, (_, i) => ({
    glyph: seasonGlyphs[season][i % seasonGlyphs[season].length],
    left: (i * 73 + 11) % 100, // %
    delay: ((i * 37) % 200) / 10, // 0..20s
    dur: 14 + ((i * 53) % 120) / 10, // 14..26s
    size: 12 + ((i * 29) % 14), // 12..25px
    sway: i % 2 ? 1 : -1,
  }));
</script>

<div class="decor" data-season={season} aria-hidden="true">
  {#each items as it, i (i)}
    <span
      class="glyph"
      style={`left:${it.left}%;animation-delay:-${it.delay}s;animation-duration:${it.dur}s;font-size:${it.size}px;--sway:${it.sway}`}
      >{it.glyph}</span
    >
  {/each}
</div>

<style>
  .decor {
    position: fixed;
    inset: 0;
    overflow: hidden;
    pointer-events: none;
    z-index: 1; /* above page background, below modals/player (their z-index is higher) */
  }
  .glyph {
    position: absolute;
    top: -6%;
    opacity: 0.5;
    animation-name: fall;
    animation-timing-function: linear;
    animation-iteration-count: infinite;
    text-shadow: 0 1px 2px rgba(0, 0, 0, 0.15);
  }
  .decor[data-season='newyear'] .glyph {
    color: color-mix(in srgb, var(--accent) 30%, #9ecbff);
  }
  .decor[data-season='halloween'] .glyph {
    opacity: 0.45;
  }
  .decor[data-season='musicday'] .glyph {
    color: var(--accent);
    opacity: 0.35;
  }
  @keyframes fall {
    0% {
      transform: translateY(-4vh) translateX(0) rotate(0deg);
    }
    100% {
      transform: translateY(108vh) translateX(calc(var(--sway) * 6vw)) rotate(60deg);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .decor {
      display: none;
    }
  }
</style>
