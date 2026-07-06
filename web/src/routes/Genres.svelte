<script lang="ts">
  // Genre map, deterministic edition. Force simulation turned ~100 genres
  // into a tangled blob, so the layout is now computed, not simulated:
  //  1. Greedy clustering: walk genres by size (desc); an unclaimed genre
  //     becomes a HUB and claims its unclaimed neighbours as satellites.
  //  2. Inside a cluster the hub sits in the middle, satellites go onto
  //     concentric rings — the strongest-linked ones on the innermost ring.
  //  3. Clusters are packed on an elliptical spiral from the centre out:
  //     unlinked singles first (the middle is theirs), then clusters by hub
  //     size ascending — the biggest genres end up at the outskirts.
  // No overlaps by construction, same picture on every load. Cross-cluster
  // links draw only on hover/selection (and in edit mode) — that is what
  // used to turn into the hairball.
  import { onMount, tick as domTick } from 'svelte';
  import { api } from '../api/client';
  import { user } from '../stores/auth';
  import Icon from '../lib/Icon.svelte';

  type RawNode = { id: string; name: string; tracks: number; artists: number; user_plays: number };
  type RawEdge = { a: string; b: string; shared: number; weight: number; manual?: boolean; hidden?: boolean };
  type GNode = RawNode & { x: number; y: number; r: number; heat: number };
  type GEdge = { a: number; b: number; shared: number; weight: number; manual: boolean; hidden: boolean; intra: boolean };

  $: isAdmin = $user?.role === 'admin';

  // Graph or plain chip list. Phones default to the list — the graph stays
  // available as an option (pannable + pinch-zoomable); the choice persists.
  const storedView = localStorage.getItem('genres:view');
  let viewMode: 'graph' | 'list' =
    storedView === 'graph' || storedView === 'list'
      ? storedView
      : window.matchMedia('(max-width: 700px)').matches
        ? 'list'
        : 'graph';
  async function setView(v: 'graph' | 'list') {
    viewMode = v;
    localStorage.setItem('genres:view', v);
    if (v === 'graph') {
      await domTick(); // svg mounts after the switch — only then can we fit
      fit();
    } else {
      editMode = false;
      sel = [];
    }
  }

  let nodes: GNode[] = [];
  let edges: GEdge[] = []; // includes hidden ones (flagged) for the edit mode
  let neighbors: Set<number>[] = [];
  let error = '';
  let loading = true;
  let hovered = -1;

  // ── Viewport (world-coordinate rect shown by the SVG) ──────────────────
  let svgEl: SVGSVGElement;
  let view = { x: -450, y: -300, w: 900, h: 600 };
  let userView = false; // once the user zooms/pans, auto-fit backs off
  $: vb = `${view.x} ${view.y} ${view.w} ${view.h}`;

  // fit sizes the viewport to the graph, matching the element's aspect ratio
  // so world units map 1:1 to both axes (no letterboxing → pan math is exact).
  function fit() {
    if (!nodes.length || !svgEl) return;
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
    let w = maxX - minX + pad * 2;
    let h = maxY - minY + pad * 2;
    const rect = svgEl.getBoundingClientRect();
    const aspect = rect.width > 0 && rect.height > 0 ? rect.width / rect.height : 1.5;
    if (w / h < aspect) w = h * aspect;
    else h = w / aspect;
    view = { x: (minX + maxX) / 2 - w / 2, y: (minY + maxY) / 2 - h / 2, w, h };
  }

  function zoomAt(clientX: number, clientY: number, factor: number) {
    userView = true;
    const rect = svgEl.getBoundingClientRect();
    const px = view.x + ((clientX - rect.left) / rect.width) * view.w;
    const py = view.y + ((clientY - rect.top) / rect.height) * view.h;
    const nw = Math.min(8000, Math.max(60, view.w * factor));
    const k = nw / view.w;
    view = { x: px - (px - view.x) * k, y: py - (py - view.y) * k, w: nw, h: view.h * k };
  }

  function onWheel(ev: WheelEvent) {
    ev.preventDefault();
    zoomAt(ev.clientX, ev.clientY, Math.exp(ev.deltaY * 0.0012));
  }

  function zoomCenter(factor: number) {
    const rect = svgEl.getBoundingClientRect();
    zoomAt(rect.left + rect.width / 2, rect.top + rect.height / 2, factor);
  }

  let panning = false;
  let moved = false;
  let startX = 0,
    startY = 0,
    startVX = 0,
    startVY = 0;
  // Touch: two active pointers = pinch zoom around their midpoint.
  const pointers = new Map<number, { x: number; y: number }>();
  let pinchDist = 0;
  function pinch(): { d: number; mx: number; my: number } {
    const [p1, p2] = [...pointers.values()];
    return { d: Math.hypot(p2.x - p1.x, p2.y - p1.y), mx: (p1.x + p2.x) / 2, my: (p1.y + p2.y) / 2 };
  }
  function onPointerDown(ev: PointerEvent) {
    if (ev.pointerType === 'mouse' && ev.button !== 0) return;
    pointers.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });
    // NO setPointerCapture here: capturing retargets the subsequent click to
    // the svg, so genre links never receive it (clicks went dead). Capture
    // starts only once an actual drag is detected below.
    if (pointers.size === 2) {
      svgEl.setPointerCapture(ev.pointerId);
      panning = false;
      moved = true; // a pinch is never a click
      pinchDist = pinch().d;
      return;
    }
    panning = true;
    moved = false;
    startX = ev.clientX;
    startY = ev.clientY;
    startVX = view.x;
    startVY = view.y;
  }
  function onPointerMove(ev: PointerEvent) {
    if (!pointers.has(ev.pointerId)) return;
    pointers.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });
    if (pointers.size === 2) {
      const { d, mx, my } = pinch();
      if (pinchDist > 0 && d > 0) zoomAt(mx, my, pinchDist / d);
      pinchDist = d;
      return;
    }
    if (!panning) return;
    const dx = ev.clientX - startX;
    const dy = ev.clientY - startY;
    if (!moved && Math.abs(dx) + Math.abs(dy) < 5) return; // click, not a drag
    if (!moved) svgEl.setPointerCapture(ev.pointerId); // real drag → capture now
    moved = true;
    userView = true;
    const rect = svgEl.getBoundingClientRect();
    view = {
      ...view,
      x: startVX - (dx / rect.width) * view.w,
      y: startVY - (dy / rect.height) * view.h,
    };
  }
  function onPointerUp(ev: PointerEvent) {
    pointers.delete(ev.pointerId);
    pinchDist = 0;
    panning = false;
  }
  function refit() {
    userView = false;
    fit();
  }

  // ── Data & layout ────────────────────────────────────────────────────────
  onMount(() => {
    void reload();
    const onResize = () => {
      if (!userView) fit();
    };
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  });

  async function reload() {
    try {
      const res = await api.get<{ nodes: RawNode[]; edges: RawEdge[] }>('/genres/map');
      init(res.nodes ?? [], res.edges ?? []);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }

  function init(raw: RawNode[], rawEdges: RawEdge[]) {
    if (raw.length === 0) {
      nodes = [];
      edges = [];
      return;
    }
    const idx = new Map<string, number>();
    const maxTracks = Math.max(1, ...raw.map((n) => n.tracks));
    const maxPlays = Math.max(1, ...raw.map((n) => n.user_plays));
    nodes = raw.map((n, i) => {
      idx.set(n.id, i);
      return {
        ...n,
        x: 0,
        y: 0,
        r: 8 + 26 * Math.sqrt(n.tracks / maxTracks),
        heat: n.user_plays / maxPlays,
      };
    });

    // Keep each node's top-3 strongest AUTO edges (union) — the full clique
    // of weight-1 noise drowns any real library. Manual and hidden edges
    // bypass the cut: the admin placed/needs them explicitly.
    const auto = rawEdges.filter((e) => !e.manual && !e.hidden);
    const per = new Map<string, RawEdge[]>();
    for (const e of auto) {
      for (const end of [e.a, e.b]) {
        const list = per.get(end) ?? [];
        list.push(e);
        per.set(end, list);
      }
    }
    const keep = new Set<RawEdge>(rawEdges.filter((e) => e.manual || e.hidden));
    for (const list of per.values()) {
      list.sort((x, y) => y.shared - x.shared);
      for (const e of list.slice(0, 3)) keep.add(e);
    }
    edges = [...keep]
      .filter((e) => idx.has(e.a) && idx.has(e.b))
      .map((e) => ({
        a: idx.get(e.a)!,
        b: idx.get(e.b)!,
        shared: e.shared,
        weight: e.weight,
        manual: !!e.manual,
        hidden: !!e.hidden,
        intra: false,
      }));

    neighbors = nodes.map(() => new Set<number>());
    const strength = new Map<string, number>();
    for (const e of edges) {
      if (e.hidden) continue;
      neighbors[e.a].add(e.b);
      neighbors[e.b].add(e.a);
      const key = e.a < e.b ? `${e.a}_${e.b}` : `${e.b}_${e.a}`;
      strength.set(key, Math.max(strength.get(key) ?? 0, e.manual ? 999 : e.shared));
    }
    const linkShared = (i: number, j: number) => strength.get(i < j ? `${i}_${j}` : `${j}_${i}`) ?? 0;

    // Only STRONG links (≥2 shared artists, or admin-made) drive the layout:
    // a single boundary artist — usually one compilation — otherwise welds
    // half the library together. Weak links stay hover-only.
    const strong = nodes.map(() => new Set<number>());
    for (const e of edges) {
      if (e.hidden || (e.shared < 2 && !e.manual)) continue;
      strong[e.a].add(e.b);
      strong[e.b].add(e.a);
    }

    // 1) Greedy clustering. Hubness = ARTIST count, not track count: a
    // ten-artist tag with a huge discography (rnr, tradjazz…) is a blob, not
    // a hub, and must not swallow rock/Pop. A satellite must be clearly
    // smaller than its hub (≤ half the artists) AND have no dependents of its
    // own — jazz must stay a hub for tradjazz/vocaljazz instead of vanishing
    // into Pop's ring. Near-peers stay hubs; their link shows on hover.
    const hasDependents = nodes.map((_, j) =>
      [...strong[j]].some((k) => nodes[k].artists * 2 <= nodes[j].artists),
    );
    const clusterOf = new Array<number>(nodes.length).fill(-1);
    const clusters: { hub: number; sats: number[] }[] = [];
    const byHubness = nodes
      .map((_, i) => i)
      .sort((a, b) => nodes[b].artists - nodes[a].artists || nodes[b].r - nodes[a].r);
    for (const i of byHubness) {
      if (clusterOf[i] !== -1) continue;
      const c = clusters.length;
      clusterOf[i] = c;
      const sats = [...strong[i]]
        .filter((j) => clusterOf[j] === -1 && nodes[j].artists * 2 <= nodes[i].artists && !hasDependents[j])
        .sort((a, b) => linkShared(i, b) - linkShared(i, a));
      for (const j of sats) clusterOf[j] = c;
      clusters.push({ hub: i, sats });
    }
    for (const e of edges) e.intra = clusterOf[e.a] === clusterOf[e.b];

    // Half of the rendered label width — text, not circles, is what actually
    // collides on a map of one-word tags, so the packer spaces by it.
    const labelHalf = (i: number) => Math.min(64, 3.4 * nodes[i].name.length);

    // 2) Rings inside a cluster; returns local positions + bounding radius.
    const ringLayout = (c: { hub: number; sats: number[] }) => {
      const pos = new Map<number, { x: number; y: number }>();
      pos.set(c.hub, { x: 0, y: 0 });
      let base = nodes[c.hub].r;
      const remaining = [...c.sats];
      let ring = 0;
      while (remaining.length) {
        const rmax = Math.max(...remaining.map((j) => nodes[j].r));
        const lmax = Math.max(...remaining.map((j) => labelHalf(j)));
        const ringR = base + rmax + 20;
        const spacing = Math.max(rmax + 14, lmax);
        const cap = Math.max(1, Math.floor((Math.PI * ringR) / spacing));
        const take = remaining.splice(0, cap);
        take.forEach((j, k) => {
          const ang = (k / take.length) * 2 * Math.PI + ring * 0.7;
          pos.set(j, { x: Math.cos(ang) * ringR, y: Math.sin(ang) * ringR });
        });
        base = ringR + rmax + 14; // label line under the circles
        ring++;
      }
      // Bounding radius: rings+labels below, or the hub's own label width —
      // whichever sticks out further (matters for label-heavy singletons).
      return { pos, R: Math.max(base + 16, labelHalf(c.hub) * 0.85) };
    };

    // 3) Pack cluster circles on an elliptical spiral from the centre out.
    // A cluster starts its spiral walk toward its strongest already-placed
    // relative, so related clusters land on the same side of the map.
    const placed: { x: number; y: number; R: number }[] = [];
    const positioned = new Array<boolean>(nodes.length).fill(false);
    // keepOut: the whole cluster disc must stay outside this radius from the
    // origin (checked in REAL coordinates — the elliptical squeeze makes the
    // polar radius of the walk an overestimate of the true distance).
    const place = (R: number, seedAng: number, keepOut = 0) => {
      if (!placed.length && keepOut <= 0) {
        placed.push({ x: 0, y: 0, R });
        return { x: 0, y: 0 };
      }
      let r = Math.max(1, keepOut > 0 ? keepOut + R : 1);
      let ang = seedAng;
      for (let guard = 0; guard < 100000; guard++) {
        const x = Math.cos(ang) * r;
        const y = Math.sin(ang) * r * 0.72; // squeeze → widescreen ellipse
        if (
          (keepOut <= 0 || Math.hypot(x, y) >= keepOut + R) &&
          placed.every((p) => Math.hypot(x - p.x, y - p.y) > p.R + R + 14)
        ) {
          placed.push({ x, y, R });
          return { x, y };
        }
        const dAng = 9 / Math.max(9, r); // ~9-unit arc steps
        ang += dAng;
        r += 2.2 * dAng;
      }
      return { x: r, y: 0 };
    };

    // The centre belongs ONLY to genres with no links at all (not even a
    // single shared artist). Weakly-linked ones pack OUTSIDE the central
    // core, starting their spiral toward their strongest partner.
    const singles = clusters
      .filter((c) => !c.sats.length && neighbors[c.hub].size === 0)
      .sort((a, b) => nodes[a.hub].r - nodes[b.hub].r);
    const linked = clusters
      .filter((c) => c.sats.length || neighbors[c.hub].size > 0)
      .sort((a, b) => nodes[a.hub].r - nodes[b.hub].r);

    const put = (c: { hub: number; sats: number[] }, coreKeepOut: number) => {
      const { pos, R } = ringLayout(c);
      let seedAng = c.hub * 2.399963; // golden angle — spread by default
      let best = 0;
      for (const j of neighbors[c.hub]) {
        if (positioned[j] && linkShared(c.hub, j) > best) {
          best = linkShared(c.hub, j);
          seedAng = Math.atan2(nodes[j].y / 0.72, nodes[j].x);
        }
      }
      const at = place(R, seedAng, coreKeepOut);
      for (const [j, p] of pos) {
        nodes[j].x = at.x + p.x;
        nodes[j].y = at.y + p.y;
        positioned[j] = true;
      }
    };

    for (const c of singles) put(c, 0);
    let coreR = 0; // the unlinked core stays untouched by linked clusters
    for (const p of placed) coreR = Math.max(coreR, Math.hypot(p.x, p.y) + p.R);
    for (const c of linked) put(c, coreR + 24);
    nodes = nodes;
    void domTick().then(() => {
      if (!userView) fit();
    });
  }

  // ── Admin link editing ─────────────────────────────────────────────────
  let editMode = false;
  let sel: number[] = [];
  let saving = false;
  const STRENGTHS = [
    { label: 'слабая', w: 0.25 },
    { label: 'средняя', w: 0.5 },
    { label: 'сильная', w: 0.9 },
  ];

  function toggleEdit() {
    editMode = !editMode;
    sel = [];
  }

  function nodeClick(ev: MouseEvent, i: number) {
    if (moved) {
      ev.preventDefault();
      return;
    }
    if (!editMode) return; // plain mode: let the link navigate
    ev.preventDefault();
    if (sel.includes(i)) sel = sel.filter((s) => s !== i);
    else sel = [...sel, i].slice(-2);
  }

  $: pairEdge =
    sel.length === 2
      ? (edges.find((e) => (e.a === sel[0] && e.b === sel[1]) || (e.a === sel[1] && e.b === sel[0])) ?? null)
      : null;

  async function setLink(mode: 'add' | 'hide', weight = 0.5) {
    if (sel.length !== 2 || saving) return;
    saving = true;
    try {
      await api.put('/admin/genres/links', { a: nodes[sel[0]].id, b: nodes[sel[1]].id, mode, weight });
      await reloadKeepingSelection();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      saving = false;
    }
  }

  async function resetLink() {
    if (sel.length !== 2 || saving) return;
    saving = true;
    try {
      await api.del(`/admin/genres/links?a=${nodes[sel[0]].id}&b=${nodes[sel[1]].id}`);
      await reloadKeepingSelection();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      saving = false;
    }
  }

  async function reloadKeepingSelection() {
    const selIds = sel.map((i) => nodes[i]?.id);
    await reload();
    sel = selIds.map((id) => nodes.findIndex((n) => n.id === id)).filter((i) => i >= 0);
  }
</script>

<div class="head">
  <h1>Жанры</h1>
  {#if nodes.length}
    <div class="seg" role="tablist" aria-label="Вид">
      <button class:on={viewMode === 'graph'} on:click={() => setView('graph')}>Карта</button>
      <button class:on={viewMode === 'list'} on:click={() => setView('list')}>Список</button>
    </div>
    {#if isAdmin && viewMode === 'graph'}
      <button class="editbtn" class:on={editMode} on:click={toggleEdit}>
        <Icon name="edit" size={14} />
        {editMode ? 'Готово' : 'Настроить связи'}
      </button>
    {/if}
  {/if}
</div>
{#if error}<p class="err">{error}</p>{/if}
{#if !loading && !nodes.length}
  <p class="muted">Пока нет жанров с треками в каталоге.</p>
{/if}

{#if nodes.length && viewMode === 'list'}
  <ul class="chips">
    {#each nodes as n (n.id)}
      <li>
        <a href={'#/music/genres/' + n.id}>{n.name}<span class="cnt">{n.tracks}</span></a>
      </li>
    {/each}
  </ul>
{/if}

{#if nodes.length && viewMode === 'graph'}
  <p class="legend muted">
    {#if editMode}
      Выберите два жанра, чтобы добавить, скрыть или сбросить связь между ними. Пунктир — скрытые связи.
    {:else}
      Размер круга — количество треков, насыщенность — сколько слушаете вы. Жанры сгруппированы по общим артистам;
      наведите на жанр, чтобы увидеть его связи с другими группами.
    {/if}
  </p>
  <div class="map">
    <svg
      bind:this={svgEl}
      viewBox={vb}
      preserveAspectRatio="xMidYMid slice"
      role="img"
      aria-label="Карта жанров"
      on:wheel={onWheel}
      on:pointerdown={onPointerDown}
      on:pointermove={onPointerMove}
      on:pointerup={onPointerUp}
      on:pointercancel={onPointerUp}
      on:dblclick={refit}
    >
      {#each edges as e}
        {#if e.hidden
          ? editMode
          : e.intra ||
            editMode ||
            hovered === e.a ||
            hovered === e.b ||
            sel.includes(e.a) ||
            sel.includes(e.b)}
          <line
            class="edge"
            class:manual={e.manual}
            class:ghost={e.hidden}
            class:cross={!e.intra && !e.hidden}
            class:dim={hovered >= 0 && hovered !== e.a && hovered !== e.b}
            x1={nodes[e.a].x}
            y1={nodes[e.a].y}
            x2={nodes[e.b].x}
            y2={nodes[e.b].y}
            stroke-width={0.6 + 3 * e.weight}
          >
            <title>{e.manual ? 'Ручная связь' : `Общих артистов: ${e.shared}`}{e.hidden ? ' (скрыта)' : ''}</title>
          </line>
        {/if}
      {/each}
      {#each nodes as n, i (n.id)}
        <a href={'#/music/genres/' + n.id} on:click={(ev) => nodeClick(ev, i)}>
          <g
            class="node"
            class:dim={hovered >= 0 && hovered !== i && !neighbors[hovered]?.has(i) && !sel.includes(i)}
            class:sel={sel.includes(i)}
            class:tiny={n.r < 12}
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

    <div class="zoomctl">
      <button title="Приблизить" on:click={() => zoomCenter(1 / 1.4)}><Icon name="plus" size={16} /></button>
      <button title="Отдалить" on:click={() => zoomCenter(1.4)}><Icon name="minus" size={16} /></button>
      <button title="Вписать карту" on:click={refit}><Icon name="maximize" size={16} /></button>
    </div>

    {#if editMode && sel.length === 2}
      <div class="panel card">
        <div class="pair">
          <b>{nodes[sel[0]].name}</b> — <b>{nodes[sel[1]].name}</b>
          <span class="muted">
            {#if pairEdge?.hidden}связь скрыта{:else if pairEdge?.manual}ручная связь{:else if pairEdge}
              общих артистов: {pairEdge.shared}{:else}связи нет{/if}
          </span>
        </div>
        <div class="actions">
          {#if !pairEdge || pairEdge.hidden}
            {#each STRENGTHS as s}
              <button disabled={saving} on:click={() => setLink('add', s.w)}>Связать ({s.label})</button>
            {/each}
          {:else}
            <button disabled={saving} on:click={() => setLink('hide')}>Скрыть связь</button>
            {#if !pairEdge.manual}
              {#each STRENGTHS as s}
                <button disabled={saving} on:click={() => setLink('add', s.w)}>Сила: {s.label}</button>
              {/each}
            {/if}
          {/if}
          {#if pairEdge?.manual || pairEdge?.hidden}
            <button disabled={saving} on:click={resetLink}>Сбросить (как в библиотеке)</button>
          {/if}
          <button disabled={saving} on:click={() => (sel = [])}>Отмена</button>
        </div>
      </div>
    {/if}
  </div>
{/if}

<style>
  .head {
    display: flex;
    align-items: center;
    gap: 1rem;
    flex-wrap: wrap;
  }
  .seg {
    display: inline-flex;
    border: 1px solid var(--border);
    border-radius: var(--radius-pill);
    overflow: hidden;
    background: var(--bg-primary);
  }
  .seg button {
    padding: 0.3rem 0.9rem;
    border: none;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
    font: inherit;
  }
  .seg button.on {
    background: var(--bg-secondary);
    color: var(--text-primary);
  }
  .chips {
    list-style: none;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .chips a {
    display: inline-flex;
    align-items: center;
    gap: 0.45rem;
    padding: 0.3rem 0.7rem;
    background: var(--bg-secondary);
    border-radius: var(--radius-pill);
    color: inherit;
    text-decoration: none;
  }
  .chips a:hover {
    color: var(--accent);
  }
  .chips .cnt {
    color: var(--text-secondary);
    font-size: 0.8rem;
  }
  .editbtn {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.3rem 0.8rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-pill);
    background: var(--bg-secondary);
    color: var(--text-primary);
    cursor: pointer;
  }
  .editbtn.on {
    border-color: var(--accent);
    color: var(--accent);
  }
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
  .legend {
    font-size: 0.85rem;
    margin: -0.2rem 0 0.6rem;
  }
  .map {
    position: relative;
  }
  svg {
    width: 100%;
    height: calc(100vh - var(--header-height) - var(--player-height) - 150px);
    min-height: 400px;
    display: block;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-primary);
    cursor: grab;
    touch-action: none;
  }
  svg:active {
    cursor: grabbing;
  }
  @media (max-width: 700px) {
    svg {
      height: 62vh;
      min-height: 300px;
    }
    .legend {
      font-size: 0.8rem;
    }
  }
  /* One clean capsule; flex centering — display:grid inside <button> is
     unreliable (Firefox), which left the icons visibly off-centre. */
  .zoomctl {
    position: absolute;
    top: 0.6rem;
    right: 0.6rem;
    display: flex;
    flex-direction: column;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    overflow: hidden;
    background: var(--bg-secondary);
    box-shadow: 0 2px 10px rgba(0, 0, 0, 0.25);
  }
  .zoomctl button {
    width: 34px;
    height: 34px;
    padding: 0;
    margin: 0;
    line-height: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    border: none;
    background: transparent;
    color: var(--text-primary);
    cursor: pointer;
  }
  .zoomctl button :global(svg) {
    display: block;
    vertical-align: middle;
  }
  .zoomctl button + button {
    border-top: 1px solid var(--border);
  }
  .zoomctl button:hover {
    background: var(--bg-primary);
    color: var(--accent);
  }
  .panel {
    position: absolute;
    left: 50%;
    bottom: 0.8rem;
    transform: translateX(-50%);
    max-width: min(92%, 640px);
    padding: 0.7rem 1rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    box-shadow: 0 6px 24px rgba(0, 0, 0, 0.35);
  }
  .pair {
    margin-bottom: 0.5rem;
  }
  .pair .muted {
    margin-left: 0.5rem;
    font-size: 0.85rem;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
  }
  .actions button {
    padding: 0.25rem 0.7rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-pill);
    background: var(--bg-primary);
    color: var(--text-primary);
    cursor: pointer;
  }
  .actions button:hover:not(:disabled) {
    border-color: var(--accent);
    color: var(--accent);
  }
  /* var(--border) melts into the dark background — links must be readable. */
  .edge {
    stroke: var(--text-secondary);
    opacity: 0.55;
    transition: opacity 0.15s ease;
  }
  .edge.manual {
    stroke: var(--accent);
    opacity: 0.75;
  }
  .edge.cross {
    stroke: var(--accent);
    opacity: 0.6;
  }
  .edge.ghost {
    stroke-dasharray: 5 5;
    opacity: 0.45;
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
    user-select: none;
  }
  .node:hover circle,
  .node.sel circle {
    stroke: var(--accent);
    stroke-width: 2.5;
  }
  /* Tiny one-off tags keep their labels (hiding them read as a bug), just
     in a smaller type; spacing in the packer accounts for label width. */
  .node.tiny text {
    font-size: 9px;
  }
  .dim {
    opacity: 0.15;
  }
  a {
    cursor: pointer;
  }
</style>
