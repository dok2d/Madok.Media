import { writable } from 'svelte/store';

// Styled replacements for the browser's confirm/alert/prompt dialogs.
export interface Dialog {
  kind: 'confirm' | 'alert' | 'prompt';
  message: string;
  okLabel: string;
  cancelLabel: string;
  danger: boolean;
  inputValue: string;
  resolve: (v: boolean | string | null) => void;
}

export const dialog = writable<Dialog | null>(null);

export function confirmModal(
  message: string,
  opts: { ok?: string; cancel?: string; danger?: boolean } = {},
): Promise<boolean> {
  return new Promise((resolve) =>
    dialog.set({
      kind: 'confirm',
      message,
      okLabel: opts.ok ?? 'OK',
      cancelLabel: opts.cancel ?? 'Отмена',
      danger: opts.danger ?? false,
      inputValue: '',
      resolve: (v) => resolve(v === true),
    }),
  );
}

export function alertModal(message: string): Promise<void> {
  return new Promise((resolve) =>
    dialog.set({
      kind: 'alert',
      message,
      okLabel: 'OK',
      cancelLabel: '',
      danger: false,
      inputValue: '',
      resolve: () => resolve(),
    }),
  );
}

export function promptModal(message: string, value = ''): Promise<string | null> {
  return new Promise((resolve) =>
    dialog.set({
      kind: 'prompt',
      message,
      okLabel: 'OK',
      cancelLabel: 'Отмена',
      danger: false,
      inputValue: value,
      resolve: (v) => resolve(typeof v === 'string' ? v : null),
    }),
  );
}
