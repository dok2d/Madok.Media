import { writable } from 'svelte/store';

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

// keyOf builds a normalised key string like "Shift+ArrowRight" or "Space".
function keyOf(e: KeyboardEvent): string {
  const parts: string[] = [];
  if (e.shiftKey) parts.push('Shift');
  if (e.ctrlKey) parts.push('Ctrl');
  if (e.altKey) parts.push('Alt');
  parts.push(e.key === ' ' ? 'Space' : e.key);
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
  return tag === 'INPUT' || tag === 'TEXTAREA' || el.isContentEditable;
}

let installed = false;

export function installHotkeys(): void {
  if (installed) return;
  installed = true;
  document.addEventListener('keydown', (e) => {
    const key = keyOf(e);
    // In editable fields ignore everything except Escape.
    if (isEditable(e.target) && key !== 'Escape') return;

    const ctxHandler = handlers[currentContext][key] || handlers.global[key];
    if (ctxHandler) {
      e.preventDefault();
      ctxHandler(e);
    }
  });
}
