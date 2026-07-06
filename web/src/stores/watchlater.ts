// «Смотреть позже»: the id sets drive the bookmark badges on video cards.
// Loaded lazily once per session; toggles are optimistic with rollback.
import { writable, get } from 'svelte/store';
import { api } from '../api/client';

export type WLKind = 'item' | 'container';

export const wlItems = writable<Set<string>>(new Set());
export const wlContainers = writable<Set<string>>(new Set());

let loaded = false;
export async function ensureWatchLater(): Promise<void> {
  if (loaded) return;
  loaded = true;
  try {
    const r = await api.get<{ item_ids: string[]; container_ids: string[] }>('/video/watch-later');
    wlItems.set(new Set(r.item_ids ?? []));
    wlContainers.set(new Set(r.container_ids ?? []));
  } catch {
    loaded = false; // retry on next card mount
  }
}

function storeFor(kind: WLKind) {
  return kind === 'item' ? wlItems : wlContainers;
}

export function inWatchLater(kind: WLKind, id: string): boolean {
  return get(storeFor(kind)).has(id);
}

export async function toggleWatchLater(kind: WLKind, id: string): Promise<void> {
  const store = storeFor(kind);
  const had = get(store).has(id);
  store.update((s) => {
    const next = new Set(s);
    if (had) next.delete(id);
    else next.add(id);
    return next;
  });
  try {
    if (had) await api.del(`/video/watch-later/${kind}/${id}`);
    else await api.post('/video/watch-later', { kind, id });
  } catch {
    store.update((s) => {
      const next = new Set(s);
      if (had) next.add(id);
      else next.delete(id);
      return next;
    });
  }
}
