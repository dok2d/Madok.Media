import { writable } from 'svelte/store';
import { handleSpatialKey } from './spatialnav';

// Hotkey context drives which actions some keys map to (e.g. Shift+Right is
// "next chapter" in video but "seek forward" elsewhere). Players (stage 08/09)
// register their handlers; stage 07 provides the infrastructure.

export type HotkeyContext = 'global' | 'audio' | 'video';

export const hotkeyContext = writable<HotkeyContext>('global');

export type Handler = (e: KeyboardEvent) => void;
type HandlerMap = Partial<Record<string, Handler>>;

const handlers: Record<HotkeyContext, HandlerMap> = {
  global: {},
  audio: {},
  video: {},
};

let currentContext: HotkeyContext = 'global';
hotkeyContext.subscribe((c) => (currentContext = c));

// keyOf builds a normalised key string like "Shift+ArrowRight" or "Space" from
// the produced character (e.key). This is layout-dependent for letters/symbols.
function keyOf(e: KeyboardEvent): string {
  return withMods(e, e.key === ' ' ? 'Space' : e.key);
}

// codeOf is the layout-INDEPENDENT counterpart: it derives the key token from
// the physical key (e.code), so letter/punctuation shortcuts work on non-Latin
// layouts (e.g. the physical "L" key emits "д" on a Russian layout). Returns
// null for keys we don't need to remap (arrows, Space, etc. already match via
// e.key). The produced token matches the registration convention used by the
// players: lowercase letters when unshifted, uppercase with Shift, and the
// shifted symbol for punctuation (so "Shift+>" etc. still match).
function codeOf(e: KeyboardEvent): string | null {
  const c = e.code;
  let ch: string | null = null;
  if (/^Key[A-Z]$/.test(c)) {
    const letter = c.slice(3);
    ch = e.shiftKey ? letter : letter.toLowerCase();
  } else if (/^Digit[0-9]$/.test(c)) {
    ch = c.slice(5);
  } else if (c === 'Comma') {
    ch = e.shiftKey ? '<' : ',';
  } else if (c === 'Period') {
    ch = e.shiftKey ? '>' : '.';
  } else if (c === 'Slash') {
    ch = e.shiftKey ? '?' : '/';
  } else {
    return null;
  }
  return withMods(e, ch);
}

function withMods(e: KeyboardEvent, key: string): string {
  const parts: string[] = [];
  if (e.shiftKey) parts.push('Shift');
  if (e.ctrlKey) parts.push('Ctrl');
  if (e.altKey) parts.push('Alt');
  parts.push(key);
  return parts.join('+');
}

export function register(context: HotkeyContext, key: string, handler: Handler): () => void {
  handlers[context][key] = handler;
  return () => {
    delete handlers[context][key];
  };
}

function isEditable(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false;
  const tag = el.tagName;
  // SELECT: arrows/space must operate the control, not seek/volume.
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || el.isContentEditable) return true;
  // Inside an open dialog, global hotkeys (d = dislike, space = play) must not fire.
  return el.closest?.('[role="dialog"]') != null;
}

let installed = false;

export function installHotkeys(): void {
  if (installed) return;
  installed = true;
  document.addEventListener('keydown', (e) => {
    const key = keyOf(e);
    // TV mode: D-pad arrows move focus (spatial nav) instead of triggering the
    // player's seek/volume shortcuts. Consumes the event when it moves focus.
    if (handleSpatialKey(e)) return;
    // In editable fields ignore everything except Escape.
    if (isEditable(e.target) && key !== 'Escape') return;

    // Try the layout-dependent key first (arrows/Space/digits), then fall back
    // to the physical-key token so letter/punctuation shortcuts work on any
    // keyboard layout.
    const code = codeOf(e);
    const ctxHandler =
      handlers[currentContext][key] ||
      handlers.global[key] ||
      (code ? handlers[currentContext][code] || handlers.global[code] : undefined);
    if (ctxHandler) {
      e.preventDefault();
      ctxHandler(e);
    }
  });
}
