// Clipboard image paste: while a page with an image-upload control is open,
// Ctrl+V with a copied picture (screenshot, image from a browser) feeds the
// same handler as the file picker. Returns an uninstaller for onMount cleanup.
export function onPasteImage(handler: (file: File) => void): () => void {
  const listener = (e: ClipboardEvent) => {
    // Don't hijack pastes aimed at text inputs.
    const t = e.target as HTMLElement | null;
    if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable)) return;
    const items = e.clipboardData?.items;
    if (!items) return;
    for (const item of items) {
      if (item.kind === 'file' && item.type.startsWith('image/')) {
        const file = item.getAsFile();
        if (file) {
          e.preventDefault();
          handler(file);
          return;
        }
      }
    }
  };
  window.addEventListener('paste', listener);
  return () => window.removeEventListener('paste', listener);
}
