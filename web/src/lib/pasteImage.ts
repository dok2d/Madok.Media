// Clipboard image paste: while a page with an image-upload control is open,
// Ctrl+V with a copied picture (screenshot, image from a browser) feeds the
// same handler as the file picker. A confirm dialog (opts.confirm) makes the
// action visible — silent uploads read as "nothing happened" when the cover
// swap is subtle. opts.when gates the whole thing (e.g. admin-only pages)
// BEFORE any dialog is shown. Returns an uninstaller for onMount cleanup.
import { confirmModal } from './modal';

export function onPasteImage(
  handler: (file: File) => void,
  opts: { confirm?: string; when?: () => boolean } = {},
): () => void {
  const listener = (e: ClipboardEvent) => {
    // Don't hijack pastes aimed at text inputs.
    const t = e.target as HTMLElement | null;
    if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable)) return;
    if (opts.when && !opts.when()) return;
    const items = e.clipboardData?.items;
    if (!items) return;
    for (const item of items) {
      if (item.kind === 'file' && item.type.startsWith('image/')) {
        const file = item.getAsFile();
        if (file) {
          e.preventDefault();
          if (opts.confirm) {
            const kb = Math.max(1, Math.round(file.size / 1024));
            void confirmModal(`${opts.confirm} (${file.type || 'изображение'}, ${kb} КБ)`, {
              ok: 'Установить',
            }).then((ok) => ok && handler(file));
          } else {
            handler(file);
          }
          return;
        }
      }
    }
  };
  window.addEventListener('paste', listener);
  return () => window.removeEventListener('paste', listener);
}
