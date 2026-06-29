// Svelte action: call `handler` when a click lands outside `node`.
// The listener is attached on the next tick so the click that mounted the
// element (e.g. opened the menu) doesn't immediately trigger it.
export function clickOutside(node: HTMLElement, handler: () => void) {
  let current = handler;
  const onClick = (e: MouseEvent) => {
    if (!node.contains(e.target as Node)) current();
  };
  const id = setTimeout(() => document.addEventListener('click', onClick), 0);
  return {
    update(h: () => void) {
      current = h;
    },
    destroy() {
      clearTimeout(id);
      document.removeEventListener('click', onClick);
    },
  };
}
