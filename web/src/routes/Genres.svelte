<script lang="ts">
  // Genre FAMILIES. The graph metaphor lost: with a real library most tags
  // are one-off junk, labels are wider than their circles, and any spatial
  // layout reads as noise. What's actually in the data is a HIERARCHY —
  // a dozen genre families (hub + satellites by shared artists) plus a pile
  // of stray tags — so that's what we draw:
  //  · one CARD per family, with the hub as an explicit heading;
  //  · member genres as chips — font size ∝ √tracks, tint = the user's own
  //    plays, ordered by link strength to the hub;
  //  · inter-family relations as a "Связи: …" row — click scrolls to the
  //    relative and flashes it, hovering a card highlights its relatives;
  //  · unlinked/weak tags collapse into a single «Прочее» card.
  // Plain HTML/flexbox: no zoom, no pan, nothing overlaps by construction,
  // works on phones as-is. Admin link editing keeps working via chip pairs.
  import { onMount } from 'svelte';
  import { api } from '../api/client';
  import { user } from '../stores/auth';
  import Icon from '../lib/Icon.svelte';

  type RawNode = { id: string; name: string; tracks: number; artists: number; user_plays: number };
  type RawEdge = { a: string; b: string; shared: number; weight: number; manual?: boolean; hidden?: boolean };
  type GNode = RawNode & { heat: number };
  type GEdge = { a: number; b: number; shared: number; weight: number; manual: boolean; hidden: boolean };
  type Family = { hub: number; members: number[]; tracks: number; related: { f: number; w: number }[] };

  $: isAdmin = $user?.role === 'admin';

  // Families or plain chip list; the choice persists (old 'graph' → families).
  const storedView = localStorage.getItem('genres:view');
  let viewMode: 'families' | 'list' =
    storedView === 'list'
      ? 'list'
      : storedView === 'families' || storedView === 'graph'
        ? 'families'
        : window.matchMedia('(max-width: 700px)').matches
          ? 'list'
          : 'families';
  function setView(v: 'families' | 'list') {
    viewMode = v;
    localStorage.setItem('genres:view', v);
    if (v === 'list') {
      editMode = false;
      sel = [];
    }
  }

  let nodes: GNode[] = [];
  let edges: GEdge[] = []; // includes hidden ones (flagged) for the edit mode
  let families: Family[] = [];
  let misc: number[] = []; // stray tags: no links, or one shared artist only
  let miscOpen = false;
  let maxTracks = 1;
  let error = '';
  let loading = true;
  let hoveredFam = -1;
  let flashFam = -1;
  let flashTimer: ReturnType<typeof setTimeout> | null = null;

  onMount(() => void reload());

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
    const idx = new Map<string, number>();
    const maxPlays = Math.max(1, ...raw.map((n) => n.user_plays));
    maxTracks = Math.max(1, ...raw.map((n) => n.tracks));
    nodes = raw.map((n, i) => {
      idx.set(n.id, i);
      return { ...n, heat: n.user_plays / maxPlays };
    });

    edges = rawEdges
      .filter((e) => idx.has(e.a) && idx.has(e.b))
      .map((e) => ({
        a: idx.get(e.a)!,
        b: idx.get(e.b)!,
        shared: e.shared,
        weight: e.weight,
        manual: !!e.manual,
        hidden: !!e.hidden,
      }));

    // Only STRONG links (≥2 shared artists, or admin-made) group genres:
    // a single boundary artist is usually one compilation.
    const strength = new Map<string, number>();
    const strong = nodes.map(() => new Set<number>());
    for (const e of edges) {
      if (e.hidden) continue;
      const key = e.a < e.b ? `${e.a}_${e.b}` : `${e.b}_${e.a}`;
      strength.set(key, Math.max(strength.get(key) ?? 0, e.manual ? 999 : e.shared));
      if (e.shared >= 2 || e.manual) {
        strong[e.a].add(e.b);
        strong[e.b].add(e.a);
      }
    }
    const linkShared = (i: number, j: number) => strength.get(i < j ? `${i}_${j}` : `${j}_${i}`) ?? 0;

    // Greedy clustering: hubness = ARTIST count (a 10-artist tag with a huge
    // discography is a blob, not a hub); a satellite must be clearly smaller
    // than its hub and have no dependents of its own (jazz stays a hub for
    // tradjazz/vocaljazz instead of dissolving into Pop).
    const hasDependents = nodes.map((_, j) =>
      [...strong[j]].some((k) => nodes[k].artists * 2 <= nodes[j].artists),
    );
    const clusterOf = new Array<number>(nodes.length).fill(-1);
    const clusters: { hub: number; sats: number[] }[] = [];
    const byHubness = nodes
      .map((_, i) => i)
      .sort((a, b) => nodes[b].artists - nodes[a].artists || nodes[b].tracks - nodes[a].tracks);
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

    // Families = clusters that have members or at least one strong link;
    // everything else (unlinked / weak-only) piles into «Прочее».
    const famClusters = clusters.filter((c) => c.sats.length > 0 || strong[c.hub].size > 0);
    misc = clusters
      .filter((c) => !c.sats.length && strong[c.hub].size === 0)
      .map((c) => c.hub)
      .sort((a, b) => nodes[b].tracks - nodes[a].tracks);

    const famIndexOfCluster = new Map<number, number>();
    families = famClusters
      .map((c) => ({
        hub: c.hub,
        members: [c.hub, ...c.sats],
        tracks: [c.hub, ...c.sats].reduce((s, j) => s + nodes[j].tracks, 0),
        related: [] as { f: number; w: number }[],
      }))
      .sort((a, b) => b.tracks - a.tracks);
    families.forEach((f, fi) => {
      for (const j of f.members) famIndexOfCluster.set(j, fi);
    });

    // Relations between families: sum of shared artists over all non-hidden
    // edges crossing the family boundary; top-3 each.
    const cross = new Map<string, number>();
    for (const e of edges) {
      if (e.hidden) continue;
      const fa = famIndexOfCluster.get(e.a);
      const fb = famIndexOfCluster.get(e.b);
      if (fa === undefined || fb === undefined || fa === fb) continue;
      const key = fa < fb ? `${fa}_${fb}` : `${fb}_${fa}`;
      cross.set(key, (cross.get(key) ?? 0) + e.shared);
    }
    for (const [key, w] of cross) {
      const [fa, fb] = key.split('_').map(Number);
      families[fa].related.push({ f: fb, w });
      families[fb].related.push({ f: fa, w });
    }
    for (const f of families) {
      f.related.sort((x, y) => y.w - x.w);
      f.related = f.related.slice(0, 3);
    }
  }

  const chipFs = (i: number) => (0.8 + 0.45 * Math.sqrt(nodes[i].tracks / maxTracks)).toFixed(2) + 'rem';
  const chipBg = (i: number) =>
    `color-mix(in srgb, var(--accent) ${Math.round(8 + 62 * nodes[i].heat)}%, var(--bg-secondary))`;

  function isRelated(from: number, to: number): boolean {
    return from >= 0 && families[from]?.related.some((r) => r.f === to);
  }
  function goFamily(fi: number) {
    document.getElementById('fam-' + nodes[families[fi].hub].id)?.scrollIntoView({
      behavior: 'smooth',
      block: 'center',
    });
    flashFam = fi;
    if (flashTimer) clearTimeout(flashTimer);
    flashTimer = setTimeout(() => (flashFam = -1), 1600);
  }

  // ── Admin link editing (pick two chips) ─────────────────────────────────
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

  function chipClick(ev: MouseEvent, i: number) {
    if (!editMode) return; // plain mode: the link navigates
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
      <button class:on={viewMode === 'families'} on:click={() => setView('families')}>Семейства</button>
      <button class:on={viewMode === 'list'} on:click={() => setView('list')}>Список</button>
    </div>
    {#if isAdmin && viewMode === 'families'}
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
  <ul class="chips plain">
    {#each [...nodes].sort((a, b) => a.name.localeCompare(b.name, 'ru')) as n (n.id)}
      <li>
        <a href={'#/music/genres/' + n.id}>{n.name}<span class="cnt">{n.tracks}</span></a>
      </li>
    {/each}
  </ul>
{/if}

{#if nodes.length && viewMode === 'families'}
  <p class="legend muted">
    {#if editMode}
      Выберите два жанра, чтобы добавить, скрыть или сбросить связь между ними.
    {:else}
      Жанры собраны в семейства по общим артистам. Размер — количество треков, насыщенность — сколько
      слушаете вы. «Связи» внизу карточки ведут к родственным семействам.
    {/if}
  </p>
  <div class="fams">
    {#each families as f, fi (nodes[f.hub].id)}
      <section
        class="fam"
        id={'fam-' + nodes[f.hub].id}
        class:kin={hoveredFam >= 0 && hoveredFam !== fi && isRelated(hoveredFam, fi)}
        class:flash={flashFam === fi}
        role="group"
        on:mouseenter={() => (hoveredFam = fi)}
        on:mouseleave={() => (hoveredFam = -1)}
      >
        <header>
          <a
            class="hub"
            class:sel={sel.includes(f.hub)}
            href={'#/music/genres/' + nodes[f.hub].id}
            style={`font-size:${chipFs(f.hub)}`}
            on:click={(ev) => chipClick(ev, f.hub)}
            title={`${nodes[f.hub].name} — треков: ${nodes[f.hub].tracks}${nodes[f.hub].user_plays ? `, ваших прослушиваний: ${nodes[f.hub].user_plays}` : ''}`}
            >{nodes[f.hub].name}</a
          >
          <span class="cnt">{f.tracks}</span>
        </header>
        {#if f.members.length > 1}
          <div class="chips">
            {#each f.members.slice(1) as j (nodes[j].id)}
              <a
                class="chip"
                class:sel={sel.includes(j)}
                href={'#/music/genres/' + nodes[j].id}
                style={`font-size:${chipFs(j)};background:${chipBg(j)}`}
                on:click={(ev) => chipClick(ev, j)}
                title={`${nodes[j].name} — треков: ${nodes[j].tracks}${nodes[j].user_plays ? `, ваших прослушиваний: ${nodes[j].user_plays}` : ''}`}
                >{nodes[j].name}</a
              >
            {/each}
          </div>
        {/if}
        {#if f.related.length}
          <footer>
            <span class="lbl">Связи:</span>
            {#each f.related as r (r.f)}
              <button
                class="rel"
                title={`Общих артистов: ${r.w}`}
                on:click={() => goFamily(r.f)}
                on:mouseenter={() => (hoveredFam = fi)}>{nodes[families[r.f].hub].name}</button
              >
            {/each}
          </footer>
        {/if}
      </section>
    {/each}

    {#if misc.length}
      <section class="fam misc">
        <header>
          <span class="hub muted">Прочее</span>
          <span class="cnt">{misc.length}</span>
        </header>
        <div class="chips">
          {#each (miscOpen ? misc : misc.slice(0, 15)) as j (nodes[j].id)}
            <a
              class="chip"
              class:sel={sel.includes(j)}
              href={'#/music/genres/' + nodes[j].id}
              style={`font-size:${chipFs(j)};background:${chipBg(j)}`}
              on:click={(ev) => chipClick(ev, j)}
              title={`${nodes[j].name} — треков: ${nodes[j].tracks}`}>{nodes[j].name}</a
            >
          {/each}
          {#if misc.length > 15}
            <button class="more" on:click={() => (miscOpen = !miscOpen)}>
              {miscOpen ? 'Свернуть' : `Ещё ${misc.length - 15}…`}
            </button>
          {/if}
        </div>
      </section>
    {/if}
  </div>

  {#if editMode && sel.length === 2}
    <div class="panel">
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
    margin: -0.2rem 0 0.8rem;
  }

  /* Plain alphabetical list. */
  .chips.plain {
    list-style: none;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .chips.plain a {
    display: inline-flex;
    align-items: center;
    gap: 0.45rem;
    padding: 0.3rem 0.7rem;
    background: var(--bg-secondary);
    border-radius: var(--radius-pill);
    color: inherit;
    text-decoration: none;
  }
  .chips.plain a:hover {
    color: var(--accent);
  }
  .cnt {
    color: var(--text-secondary);
    font-size: 0.8rem;
  }

  /* Family cards: masonry via CSS columns. */
  .fams {
    columns: 320px;
    column-gap: 1rem;
  }
  .fam {
    break-inside: avoid;
    margin: 0 0 1rem;
    padding: 0.85rem 1rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    transition:
      border-color 0.2s ease,
      box-shadow 0.2s ease;
  }
  .fam.kin {
    border-color: var(--accent);
  }
  .fam.flash {
    border-color: var(--accent);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 35%, transparent);
  }
  .fam header {
    display: flex;
    align-items: baseline;
    gap: 0.6rem;
    margin-bottom: 0.55rem;
  }
  .fam .hub {
    font-weight: 700;
    color: var(--text-primary);
    text-decoration: none;
  }
  .fam a.hub:hover {
    color: var(--accent);
  }
  .fam .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
  }
  .chip {
    padding: 0.18rem 0.6rem;
    border-radius: var(--radius-pill);
    color: var(--text-primary);
    text-decoration: none;
    line-height: 1.5;
  }
  .chip:hover {
    outline: 1px solid var(--accent);
  }
  .hub.sel,
  .chip.sel {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .fam footer {
    margin-top: 0.6rem;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.35rem;
  }
  .fam footer .lbl {
    font-size: 0.78rem;
    color: var(--text-secondary);
  }
  .rel {
    padding: 0.1rem 0.55rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-pill);
    background: var(--bg-primary);
    color: var(--text-secondary);
    font-size: 0.8rem;
    cursor: pointer;
  }
  .rel:hover {
    color: var(--accent);
    border-color: var(--accent);
  }
  .fam.misc .chip {
    background: var(--bg-primary);
  }
  .more {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
    font-size: 0.85rem;
    padding: 0.18rem 0.4rem;
  }

  /* Link-editing panel. */
  .panel {
    position: fixed;
    left: 50%;
    bottom: calc(var(--player-height) + 1rem);
    transform: translateX(-50%);
    z-index: var(--z-toast);
    max-width: min(92vw, 640px);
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
</style>
