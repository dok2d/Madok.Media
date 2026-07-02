// Themed placeholder for broken covers. A cover URL can 404 (album art never
// extracted, artist portrait not fetched yet, stale cover_path) — the browser
// then renders the "broken image" glyph. The `coverFallback` action swaps the
// <img> src to an inline SVG placeholder instead: current-theme colors (read
// from CSS variables at error time) and an icon matching the content type.
// `coverPlaceholder` returns the same SVG as a data URI for CSS
// background-image layering: `url(cover), url(placeholder)` — layers load
// independently, so the placeholder shows through when the cover 404s.

export type CoverKind = 'music' | 'film' | 'radio' | 'artist' | 'playlist';

// Lucide-style 24×24 stroke paths (subset of Icon.svelte, kept inline because
// an SVG data URI cannot reference component markup or currentColor).
const PATHS: Record<CoverKind, string> = {
  music: '<path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/>',
  film: '<rect x="2" y="2" width="20" height="20" rx="2.18"/><line x1="7" y1="2" x2="7" y2="22"/><line x1="17" y1="2" x2="17" y2="22"/><line x1="2" y1="12" x2="22" y2="12"/><line x1="2" y1="7" x2="7" y2="7"/><line x1="2" y1="17" x2="7" y2="17"/><line x1="17" y1="17" x2="22" y2="17"/><line x1="17" y1="7" x2="22" y2="7"/>',
  radio:
    '<circle cx="12" cy="12" r="2"/><path d="M16.24 7.76a6 6 0 0 1 0 8.49"/><path d="M7.76 16.24a6 6 0 0 1 0-8.49"/><path d="M19.07 4.93a10 10 0 0 1 0 14.14"/><path d="M4.93 19.07a10 10 0 0 1 0-14.14"/>',
  artist: '<path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>',
  playlist:
    '<path d="M21 15V6"/><path d="M18.5 18a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5z"/><path d="M12 12H3"/><path d="M16 6H3"/><path d="M12 18H3"/>',
};

function cssVar(name: string, fallback: string): string {
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return v || fallback;
}

// Memoized per kind + theme colors, so a theme switch regenerates the SVG.
const cache = new Map<string, string>();

export function coverPlaceholder(kind: CoverKind = 'music'): string {
  const bg = cssVar('--bg-secondary', '#2a2a2a');
  const accent = cssVar('--accent', '#7c8aff');
  const key = `${kind}|${bg}|${accent}`;
  const hit = cache.get(key);
  if (hit) return hit;
  const svg =
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 96 96">' +
    '<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">' +
    `<stop offset="0" stop-color="${accent}" stop-opacity="0.30"/>` +
    `<stop offset="1" stop-color="${accent}" stop-opacity="0.05"/>` +
    '</linearGradient></defs>' +
    `<rect width="96" height="96" fill="${bg}"/>` +
    '<rect width="96" height="96" fill="url(#g)"/>' +
    `<g transform="translate(30 30) scale(1.5)" fill="none" stroke="${accent}" stroke-opacity="0.8" ` +
    `stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">${PATHS[kind]}</g>` +
    '</svg>';
  const uri = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg);
  cache.set(key, uri);
  return uri;
}

// Svelte action: <img use:coverFallback={'film'} src=... />
export function coverFallback(node: HTMLImageElement, kind: CoverKind = 'music') {
  let k = kind;
  const onError = () => {
    if (node.src.startsWith('data:')) return; // the placeholder itself — stop
    node.src = coverPlaceholder(k);
  };
  node.addEventListener('error', onError);
  // The image may have failed before the action attached.
  if (node.complete && node.naturalWidth === 0 && node.src) onError();
  return {
    update(nk: CoverKind) {
      k = nk ?? 'music';
    },
    destroy() {
      node.removeEventListener('error', onError);
    },
  };
}
