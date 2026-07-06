<script lang="ts">
  // Genre map: force-directed graph of the library's genres. Node size ∝
  // √tracks, node "heat" ∝ the user's own plays, edges = artists shared by two
  // genres (thicker = larger share of the smaller genre's artist pool).
  // Clusters are not computed — strongly linked genres pull together and
  // form them physically. Hand-rolled simulation (~60 lines): genre counts
  // are small, O(n²) repulsion per tick is nothing, and no graph library
  // fits under our strict CSP anyway.
  import { onMount } from 'svelte';
  import { api } from '../api/client';

  type RawNode = { id: string; name: string; tracks: number; artists: number; user_plays: number };
  type RawEdge = { a: string; b: string; shared: number; weight: number };
  type GNode = RawNode & { x: number; y: number; vx: number; vy: number; r: number; heat: number };
  type GEdge = { a: number; b: number; shared: number; weight: number };

  let nodes: GNode[] = [];
  let edges: GEdge[] = [];
  let neighbors: Set<number>[] = [];
  let error = '';
  let loading = true;
  let hovered = -1;
  let raf = 0;
  let alpha = 1;
  let vb = '-450 -300 900 600';

  onMount(() => {
    (async () => {
      try {
        const res = await api.get<{ nodes: RawNode[]; edges: RawEdge[] }>('/genres/map');
        init(res.nodes ?? [], res.edges ?? []);
      } catch (e) {
        error = (e as Error).message;
      } finally {
        loading = false;
      }
    })();
    return () => cancelAnimationFrame(raf);
  });

  function init(raw: RawNode[], rawEdges: RawEdge[]) {
    if (raw.length === 0) return;
    const idx = new Map<string, number>();
    const maxTracks = Math.max(1, ...raw.map((n) => n.tracks));
    const maxPlays = Math.max(1, ...raw.map((n) => n.user_plays));
    nodes = raw.map((n, i) => {
      idx.set(n.id, i);
      const ang = (i / raw.length) * 2 * Math.PI;
      const rad = 60 + Math.random() * 220;
      return {
        ...n,
        x: Math.cos(ang) * rad,
        y: Math.sin(ang) * rad,
        vx: 0,
        vy: 0,
        r: 8 + 26 * Math.sqrt(n.tracks / maxTracks),
        heat: n.user_plays / maxPlays,
      };
    });

    // Keep each node's top-3 strongest edges (union) — the full clique of
    // weight-1 noise turns any real library into a hairball.
    const per = new Map<number, RawEdge[]>();
    for (const e of rawEdges) {
      const a = idx.get(e.a);
      const b = idx.get(e.b);
      if (a === undefined || b === undefined) continue;
      for (const end of [a, b]) {
        const list = per.get(end) ?? [];
        list.push(e);
        per.set(end, list);
      }
    }
    const keep = new Set<RawEdge>();
    for (const list of per.values()) {
      list.sort((x, y) => y.shared - x.shared);
      for (const e of list.slice(0, 3)) keep.add(e);
    }
    edges = [...keep].map((e) => ({ a: idx.get(e.a)!, b: idx.get(e.b)!, shared: e.shared, weight: e.weight }));

    neighbors = nodes.map(() => new Set<number>());
    for (const e of edges) {
      neighbors[e.a].add(e.b);
      neighbors[e.b].add(e.a);
    }

    alpha = 1;
    raf = requestAnimationFrame(tick);
  }

  function tick() {
    for (let it = 0; it < 2; it++) {
      // Pairwise repulsion + hard push when circles overlap.
      for (let i = 0; i < nodes.length; i++) {
        for (let j = i + 1; j < nodes.length; j++) {
          const a = nodes[i];
          const b = nodes[j];
          let dx = b.x - a.x;
          let dy = b.y - a.y;
          const d2 = dx * dx + dy * dy + 0.01;
          const d = Math.sqrt(d2);
          dx /= d;
          dy /= d;
          let f = 1200 / d2;
          const minD = a.r + b.r + 14;
          if (d < minD) f += (minD - d) * 0.12;
          a.vx -= dx * f * alpha;
          a.vy -= dy * f * alpha;
          b.vx += dx * f * alpha;
          b.vy += dy * f * alpha;
        }
      }
      // Springs: stronger edges are shorter and pull harder.
      for (const e of edges) {
        const a = nodes[e.a];
        const b = nodes[e.b];
        let dx = b.x - a.x;
        let dy = b.y - a.y;
        const d = Math.sqrt(dx * dx + dy * dy) + 0.01;
        dx /= d;
        dy /= d;
        const rest = a.r + b.r + 26 + 110 * (1 - e.weight);
        const f = (d - rest) * (0.008 + 0.03 * e.weight);
        a.vx += dx * f * alpha;
        a.vy += dy * f * alpha;
        b.vx -= dx * f * alpha;
        b.vy -= dy * f * alpha;
      }
      // Gravity to the centre, slightly stronger vertically → widescreen layout.
      for (const n of nodes) {
        n.vx -= n.x * 0.004 * alpha;
        n.vy -= n.y * 0.007 * alpha;
        n.vx *= 0.82;
        n.vy *= 0.82;
        n.x += n.vx;
        n.y += n.vy;
      }
    }
    alpha *= 0.99;
    nodes = nodes; // trigger Svelte reactivity

    let minX = Infinity,
      minY = Infinity,
      maxX = -Infinity,
      maxY = -Infinity;
    for (const n of nodes) {
      minX = Math.min(minX, n.x - n.r);
      minY = Math.min(minY, n.y - n.r);
      maxX = Math.max(maxX, n.x + n.r);
      maxY = Math.max(maxY, n.y + n.r + 16); // room for the label
    }
    const pad = 30;
    vb = `${minX - pad} ${minY - pad} ${maxX - minX + pad * 2} ${maxY - minY + pad * 2}`;

    if (alpha > 0.02) raf = requestAnimationFrame(tick);
  }

  function dimmed(i: number): boolean {
    return hovered >= 0 && hovered !== i && !neighbors[hovered]?.has(i);
  }
</script>

<h1>Жанры</h1>
{#if error}<p class="err">{error}</p>{/if}
{#if !loading && !nodes.length}
  <p class="muted">Пока нет жанров с треками в каталоге.</p>
{/if}

{#if nodes.length}
  <p class="legend muted">
    Размер круга — количество треков, насыщенность — сколько слушаете вы, линии — общие артисты между жанрами.
  </p>
  <svg viewBox={vb} role="img" aria-label="Карта жанров">
    {#each edges as e}
      <line
        class="edge"
        class:dim={hovered >= 0 && hovered !== e.a && hovered !== e.b}
        x1={nodes[e.a].x}
        y1={nodes[e.a].y}
        x2={nodes[e.b].x}
        y2={nodes[e.b].y}
        stroke-width={0.6 + 3 * e.weight}
      >
        <title>Общих артистов: {e.shared}</title>
      </line>
    {/each}
    {#each nodes as n, i}
      <a href={'#/music/genres/' + n.id}>
        <g
          class="node"
          class:dim={dimmed(i)}
          role="link"
          on:mouseenter={() => (hovered = i)}
          on:mouseleave={() => (hovered = -1)}
        >
          <circle
            cx={n.x}
            cy={n.y}
            r={n.r}
            style={`fill: color-mix(in srgb, var(--accent) ${Math.round(12 + 68 * n.heat)}%, var(--bg-secondary))`}
          />
          <text x={n.x} y={n.y + n.r + 12}>{n.name}</text>
          <title
            >{n.name} — треков: {n.tracks}, артистов: {n.artists}{n.user_plays
              ? `, ваших прослушиваний: ${n.user_plays}`
              : ''}</title
          >
        </g>
      </a>
    {/each}
  </svg>
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .legend {
    font-size: 0.85rem;
    margin: -0.4rem 0 0.6rem;
  }
  svg {
    width: 100%;
    height: calc(100vh - var(--header-height) - var(--player-height) - 140px);
    min-height: 360px;
    display: block;
  }
  .edge {
    stroke: var(--border);
    transition: opacity 0.15s ease;
  }
  .node circle {
    stroke: var(--border);
    stroke-width: 1;
    transition: opacity 0.15s ease;
  }
  .node text {
    fill: var(--text-primary);
    font-size: 11px;
    text-anchor: middle;
    paint-order: stroke;
    stroke: var(--bg-primary);
    stroke-width: 3px;
    stroke-linejoin: round;
    transition: opacity 0.15s ease;
  }
  .node:hover circle {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .dim {
    opacity: 0.15;
  }
  a {
    cursor: pointer;
  }
</style>
