// D-pad / arrow spatial navigation for TV mode. Moves focus to the nearest
// focusable element in the pressed direction (Enter activates it natively).
// Only active when data-tv='1' — desktop/mobile keep the players' arrow
// shortcuts (seek/volume).

type Dir = 'up' | 'down' | 'left' | 'right';

const FOCUSABLE =
  'a[href],button:not([disabled]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])';

function visible(el: HTMLElement): boolean {
  if (el.hidden) return false;
  const r = el.getBoundingClientRect();
  if (r.width === 0 && r.height === 0) return false;
  const s = getComputedStyle(el);
  return s.visibility !== 'hidden' && s.display !== 'none';
}

function focusables(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>(FOCUSABLE)).filter(visible);
}

interface Center {
  x: number;
  y: number;
}
function center(el: HTMLElement): Center {
  const r = el.getBoundingClientRect();
  return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
}

// score ranks a candidate relative to the origin for a given direction: the
// primary axis distance dominates, the cross axis adds a penalty so focus stays
// roughly in line. Candidates not in the direction are rejected (Infinity).
function score(from: Center, to: Center, dir: Dir): number {
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  const EPS = 1;
  switch (dir) {
    case 'right':
      return dx > EPS ? dx + Math.abs(dy) * 2 : Infinity;
    case 'left':
      return dx < -EPS ? -dx + Math.abs(dy) * 2 : Infinity;
    case 'down':
      return dy > EPS ? dy + Math.abs(dx) * 2 : Infinity;
    case 'up':
      return dy < -EPS ? -dy + Math.abs(dx) * 2 : Infinity;
  }
}

// move focuses the best candidate in the direction; returns whether it moved.
export function moveFocus(dir: Dir): boolean {
  const items = focusables();
  if (!items.length) return false;
  const active = document.activeElement as HTMLElement | null;

  if (!active || !items.includes(active)) {
    items[0].focus();
    items[0].scrollIntoView({ block: 'nearest', inline: 'nearest' });
    return true;
  }

  const from = center(active);
  let best: HTMLElement | null = null;
  let bestScore = Infinity;
  for (const el of items) {
    if (el === active) continue;
    const sc = score(from, center(el), dir);
    if (sc < bestScore) {
      bestScore = sc;
      best = el;
    }
  }
  if (!best) return false;
  best.focus();
  best.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  return true;
}

const ARROW: Record<string, Dir> = {
  ArrowUp: 'up',
  ArrowDown: 'down',
  ArrowLeft: 'left',
  ArrowRight: 'right',
};

export function isTVMode(): boolean {
  return (
    typeof document !== 'undefined' && document.documentElement.getAttribute('data-tv') === '1'
  );
}

// handleSpatialKey is called from the global keydown handler. Returns true when
// it consumed the event (so the caller skips player shortcuts). It never
// hijacks arrows while a form control / slider / open menu is focused — those
// need arrows for their own operation.
export function handleSpatialKey(e: KeyboardEvent): boolean {
  if (!isTVMode()) return false;
  const dir = ARROW[e.key];
  if (!dir) return false;
  const t = e.target as HTMLElement | null;
  if (t) {
    const tag = t.tagName;
    // Range sliders (volume/seek) and text fields consume arrows themselves.
    if (
      tag === 'INPUT' ||
      tag === 'TEXTAREA' ||
      tag === 'SELECT' ||
      t.isContentEditable ||
      t.getAttribute('role') === 'slider'
    ) {
      return false;
    }
  }
  const moved = moveFocus(dir);
  if (moved) e.preventDefault();
  return moved;
}
