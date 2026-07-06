<script lang="ts">
  // Genre map: force-directed graph of the library's genres. Node size ∝
  // √tracks, node "heat" ∝ the user's own plays, edges = artists shared by two
  // genres (thicker = larger share of the smaller genre's artist pool).
  // Clusters are not computed — strongly linked genres pull together and form
  // them physically. Hand-rolled simulation: genre counts are small, O(n²)
  // per tick is nothing, and no graph library fits under our strict CSP.
  //
  // The view is explorable (wheel = zoom at cursor, drag = pan, double click
  // or ⤢ = fit); it auto-fits only until the user takes over. Admins get an
  // edit mode: pick two genres → add/hide/reset the link between them
  // (genre_link_overrides on the server).
  import { onMount, tick as domTick } from 'svelte';
  import { api } from '../api/client';
  import { user } from '../stores/auth';
  import Icon from '../lib/Icon.svelte';

  type RawNode = { id: string; name: string; tracks: number; artists: number; user_plays: number };
  type RawEdge = { a: string; b: string; shared: number; weight: number; manual?: boolean; hidden?: boolean };
  type GNode = RawNode & { x: number; y: number; vx: number; vy: number; r: number; heat: number };
  type GEdge = { a: number; b: number; shared: number; weight: number; manual: boolean; hidden: boolean };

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
  let raf = 0;
  let alpha = 1;
  // Radial placement targets: node size → ring radius (big genres far out).
  let rMin = 0;
  let rMax = 1;
  let maxRad = 300;
  const Y_SQUEEZE = 1.5; // elliptical rings → widescreen layout

  // ── Viewport (world-coordinate rect shown by the SVG) ──────────────────
  let svgEl: SVGSVGElement;
  let view = { x: -450, y: -300, w: 900, h: 600 };
  let userView = false; // once the user zooms/pans, auto-fit backs off
  $: vb = `${view.x} ${view.y} ${view.w} ${view.h}`;

  function extents() {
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
    return { minX, minY, maxX, maxY };
  }

  // fit sizes the viewport to the graph, matching the element's aspect ratio
  // so world units map 1:1 to both axes (no letterboxing → pan math is exact).
  function fit() {
    if (!nodes.length || !svgEl) return;
    const { minX, minY, maxX, maxY } = extents();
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
    svgEl.setPointerCapture(ev.pointerId);
    if (pointers.size === 2) {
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

  // ── Data & simulation ──────────────────────────────────────────────────
  onMount(() => {
    void reload(false);
    return () => cancelAnimationFrame(raf);
  });

  async function reload(keepPositions: boolean) {
    try {
      const res = await api.get<{ nodes: RawNode[]; edges: RawEdge[] }>('/genres/map');
      const pos = keepPositions ? new Map(nodes.map((n) => [n.id, { x: n.x, y: n.y }])) : null;
      const selIds = sel.map((i) => nodes[i]?.id);
      init(res.nodes ?? [], res.edges ?? [], pos);
      sel = selIds.map((id) => nodes.findIndex((n) => n.id === id)).filter((i) => i >= 0);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      loading = false;
    }
  }

  function init(raw: RawNode[], rawEdges: RawEdge[], pos: Map<string, { x: number; y: number }> | null) {
    cancelAnimationFrame(raf);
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
      const ang = (i / raw.length) * 2 * Math.PI;
      const rad = 100 + Math.random() * 320;
      const p = pos?.get(n.id);
      return {
        ...n,
        x: p ? p.x : Math.cos(ang) * rad,
        y: p ? p.y : Math.sin(ang) * rad,
        vx: 0,
        vy: 0,
        r: 8 + 26 * Math.sqrt(n.tracks / maxTracks),
        heat: n.user_plays / maxPlays,
      };
    });

    // Keep each node's top-3 strongest AUTO edges (union) — the full clique
    // of weight-1 noise turns any real library into a hairball. Manual and
    // hidden edges bypass the cut: the admin placed/needs them explicitly.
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
      }));

    neighbors = nodes.map(() => new Set<number>());
    for (const e of edges) {
      if (e.hidden) continue;
      neighbors[e.a].add(e.b);
      neighbors[e.b].add(e.a);
    }

    rMin = Math.min(...nodes.map((n) => n.r));
    rMax = Math.max(...nodes.map((n) => n.r));
    maxRad = 150 + nodes.length * 7;

    alpha = pos ? 0.3 : 1; // after an edit, settle gently instead of reshuffling
    raf = requestAnimationFrame(tick);
  }

  function tick() {
    for (let it = 0; it < 2; it++) {
      // Pairwise repulsion.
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
          const f = 2600 / d2;
          a.vx -= dx * f * alpha;
          a.vy -= dy * f * alpha;
          b.vx += dx * f * alpha;
          b.vy += dy * f * alpha;
        }
      }
      // Springs: stronger edges are shorter and pull harder (hidden don't pull).
      for (const e of edges) {
        if (e.hidden) continue;
        const a = nodes[e.a];
        const b = nodes[e.b];
        let dx = b.x - a.x;
        let dy = b.y - a.y;
        const d = Math.sqrt(dx * dx + dy * dy) + 0.01;
        dx /= d;
        dy /= d;
        const rest = a.r + b.r + 44 + 170 * (1 - e.weight);
        const f = (d - rest) * (0.006 + 0.024 * e.weight);
        a.vx += dx * f * alpha;
        a.vy += dy * f * alpha;
        b.vx -= dx * f * alpha;
        b.vy -= dy * f * alpha;
      }
      // Radial placement instead of plain gravity. Three roles:
      //  · unlinked genres — firmly to the CENTRE (they have no cluster to
      //    belong to, so the middle is theirs);
      //  · the biggest genres — firmly to the OUTER ring (force grows with
      //    size², so the giants really stick to the edges);
      //  · small linked genres — barely any radial pull: their springs drag
      //    them next to the big neighbour they share artists with.
      // Rings are elliptical (y squeezed) for a widescreen layout; finite
      // targets keep every component on one screen.
      for (let i = 0; i < nodes.length; i++) {
        const n = nodes[i];
        const ex = n.x;
        const ey = n.y * Y_SQUEEZE;
        const d = Math.sqrt(ex * ex + ey * ey) + 0.01;
        const sn = rMax > rMin ? (n.r - rMin) / (rMax - rMin) : 0.5;
        const linked = neighbors[i]?.size > 0;
        const target = linked ? (0.45 + 0.55 * sn) * maxRad : 0;
        const k = linked ? 0.008 + 0.05 * sn * sn : 0.03;
        const f = ((target - d) / d) * k;
        n.vx += ex * f * alpha;
        n.vy += (ey * f * alpha) / Y_SQUEEZE;
        n.vx *= 0.82;
        n.vy *= 0.82;
        n.x += n.vx;
        n.y += n.vy;
      }
      // Hard non-overlap: directly separate intersecting circles. Runs even
      // as forces fade, so the settled layout never has stacked nodes.
      for (let pass = 0; pass < 2; pass++) {
        for (let i = 0; i < nodes.length; i++) {
          for (let j = i + 1; j < nodes.length; j++) {
            const a = nodes[i];
            const b = nodes[j];
            let dx = b.x - a.x;
            let dy = b.y - a.y;
            let d = Math.sqrt(dx * dx + dy * dy);
            const minD = a.r + b.r + 10;
            if (d >= minD) continue;
            if (d < 0.01) {
              dx = 1;
              dy = 0;
              d = 1;
            }
            const push = (minD - d) / 2 / d;
            a.x -= dx * push;
            a.y -= dy * push;
            b.x += dx * push;
            b.y += dy * push;
          }
        }
      }
    }
    alpha *= 0.99;
    nodes = nodes; // trigger Svelte reactivity
    if (!userView) fit();
    if (alpha > 0.02) raf = requestAnimationFrame(tick);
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
      await reload(true);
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
      await reload(true);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      saving = false;
    }
  }

  function dimmed(i: number): boolean {
    if (sel.includes(i)) return false;
    return hovered >= 0 && hovered !== i && !neighbors[hovered]?.has(i);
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
      Размер круга — количество треков, насыщенность — сколько слушаете вы, линии — общие артисты. Колесо или щипок —
      масштаб, перетаскивание — перемещение, двойной клик — вписать.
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
        {#if !e.hidden || editMode}
          <line
            class="edge"
            class:manual={e.manual}
            class:ghost={e.hidden}
            class:dim={hovered >= 0 && hovered !== e.a && hovered !== e.b}
            x1={nodes[e.a].x}
            y1={nodes[e.a].y}
            x2={nodes[e.b].x}
            y2={nodes[e.b].y}
            stroke-width={0.6 + 3 * e.weight}
          >
            <title
              >{e.manual ? 'Ручная связь' : `Общих артистов: ${e.shared}`}{e.hidden ? ' (скрыта)' : ''}</title
            >
          </line>
        {/if}
      {/each}
      {#each nodes as n, i}
        <a href={'#/music/genres/' + n.id} on:click={(ev) => nodeClick(ev, i)}>
          <g
            class="node"
            class:dim={dimmed(i)}
            class:sel={sel.includes(i)}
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
      <button title="Вписать карту" on:click={refit}><Icon name="maximize" size={14} /></button>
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
  /* One clean capsule instead of three floating squares. */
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
    display: grid;
    place-items: center;
    border: none;
    background: transparent;
    color: var(--text-primary);
    cursor: pointer;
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
  .edge {
    stroke: var(--border);
    transition: opacity 0.15s ease;
  }
  .edge.manual {
    stroke: var(--accent);
    opacity: 0.7;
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
  .dim {
    opacity: 0.15;
  }
  a {
    cursor: pointer;
  }
</style>
