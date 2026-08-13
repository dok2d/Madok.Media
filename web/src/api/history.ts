// Client for stage-13 history/resume endpoints.
import { api, request } from './client';
import type { Track } from './types';

export interface AudioResumeState {
  queue: Track[];
  active_index: number;
  position_seconds: number;
}

export async function startListening(trackId: string, contextType = '', contextId = ''): Promise<string> {
  const res = await api.post<{ event_id: string }>('/events/listening/start', {
    track_id: trackId,
    context_type: contextType,
    context_id: contextId,
  });
  return res.event_id;
}

export function progressListening(eventId: string, playedSeconds: number): void {
  void api.patch(`/events/listening/${eventId}`, { played_seconds: playedSeconds });
}

// completeListening uses sendBeacon when requested (page unload) so the request
// survives navigation; otherwise a normal fetch.
export function completeListening(eventId: string, playedSeconds: number, beacon = false): void {
  const url = `/api/v1/events/listening/${eventId}/complete`;
  const body = JSON.stringify({ played_seconds: playedSeconds });
  if (beacon && navigator.sendBeacon) {
    navigator.sendBeacon(url, new Blob([body], { type: 'application/json' }));
    return;
  }
  void api.patch(`/events/listening/${eventId}/complete`, { played_seconds: playedSeconds });
}

export async function getAudioResume(): Promise<AudioResumeState> {
  return api.get<AudioResumeState>('/users/me/resume/audio', undefined, false);
}

export function putAudioResume(
  tracks: Track[],
  activeIndex: number,
  positionSeconds: number,
  beacon = false,
): void {
  const state = {
    queue: tracks,
    active_index: activeIndex,
    position_seconds: positionSeconds,
  };
  if (beacon && navigator.sendBeacon) {
    const ok = navigator.sendBeacon(
      '/api/v1/users/me/resume/audio',
      new Blob([JSON.stringify(state)], { type: 'application/json' }),
    );
    // Очередь может быть в тысячи треков (>64КБ) — beacon-квота откажет и
    // вернёт false; тогда fetch с keepalive, иначе резюм молча терялся.
    if (ok) return;
    void fetch('/api/v1/users/me/resume/audio', {
      method: 'PUT',
      body: JSON.stringify(state),
      headers: { 'Content-Type': 'application/json' },
      credentials: 'include',
      keepalive: true,
    }).catch(() => {});
    return;
  }
  void request('/users/me/resume/audio', { method: 'PUT', body: state, redirectOn401: false });
}

export async function getVideoResume(type: string, id: string): Promise<number> {
  const r = await api.get<{ position_seconds: number }>(
    `/users/me/resume/video/${type}/${id}`,
    undefined,
    false,
  );
  return r.position_seconds ?? 0;
}

export function putVideoResume(type: string, id: string, positionSeconds: number, beacon = false): void {
  const body = JSON.stringify({ position_seconds: positionSeconds });
  if (beacon && navigator.sendBeacon) {
    navigator.sendBeacon(
      `/api/v1/users/me/resume/video/${type}/${id}`,
      new Blob([body], { type: 'application/json' }),
    );
    return;
  }
  void request(`/users/me/resume/video/${type}/${id}`, {
    method: 'PUT',
    body: { position_seconds: positionSeconds },
  });
}

export function markWatched(episodeId: string): void {
  void api.post(`/episodes/${episodeId}/watched`, {});
}

// markWatchedItem marks a unified video item watched (new model). The position
// is stored alongside — an empty body used to leave position_seconds = 0.
export function markWatchedItem(itemId: string, positionSeconds = 0): void {
  void api.post(`/items/${itemId}/watched`, { position_seconds: positionSeconds });
}
