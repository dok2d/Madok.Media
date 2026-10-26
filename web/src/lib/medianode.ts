// Shared dispatch for the unified node model. This is the single place that
// knows what a node click means: an audio leaf plays into the queue, a video
// leaf or a video-container group navigates, an audio folder group drills in
// (handled by the caller, which owns the local view state).

import type { MediaNode, Track } from '../api/types';
import { engine } from '../audio/engine';

// wide: a 16:9 slot — asks for the landscape variant (falls back server-side).
export function nodeCover(n: MediaNode, size = 512, wide = false): string | undefined {
  return n.cover ? `/api/v1/covers/${n.cover}?size=${size}${wide ? '&variant=wide' : ''}` : undefined;
}

// Cover-less placeholder icon (Icon name) appropriate to the node.
export function nodePlaceholder(n: MediaNode): string {
  if (n.kind === 'group') return 'folder';
  if (n.media === 'video') return 'film';
  return 'music';
}

// Navigation target for nodes that open a page. Audio leaves and audio folder
// groups return undefined — they act via play / drill instead.
export function nodeHref(n: MediaNode): string | undefined {
  if (n.kind === 'group' && n.target === 'container') return '#/video/containers/' + n.id;
  if (n.kind === 'group' && n.target === 'franchise') return '#/video/franchises/' + n.id;
  // Home preview of a folder-grouped music section: open the section drilled
  // into this folder (?g= is picked up by SectionView).
  if (n.kind === 'group' && n.target === 'section' && n.section_id)
    return '#/music/sections/' + n.section_id + '?g=' + encodeURIComponent(n.title);
  if (n.kind === 'leaf' && n.media === 'video') return '#/video/items/' + n.id;
  return undefined;
}

// True when a node drills into inlined children (an audio folder group).
export function isDrillGroup(n: MediaNode): boolean {
  return n.kind === 'group' && !!n.children;
}

// Play an audio leaf within the audio leaves of its level, preserving order.
export function playAudioLeaf(levelLeaves: MediaNode[], node: MediaNode): void {
  const audio = levelLeaves.filter((n) => n.kind === 'leaf' && n.media === 'audio' && n.track);
  const tracks = audio.map((n) => n.track as Track);
  const idx = Math.max(0, audio.indexOf(node));
  engine.playQueue(tracks, idx);
}

export function audioTracksOf(leaves: MediaNode[]): Track[] {
  return leaves.filter((n) => n.kind === 'leaf' && n.media === 'audio' && n.track).map((n) => n.track as Track);
}

// collectAudioTracks flattens a level's audio leaves INCLUDING nested groups
// (podcast → seasons → episodes), preserving order — so "play" at the podcast
// level queues the whole podcast.
export function collectAudioTracks(set: { groups: MediaNode[]; leaves: MediaNode[] }): Track[] {
  const out = audioTracksOf(set.leaves);
  for (const g of set.groups) {
    if (g.children) out.push(...collectAudioTracks(g.children));
  }
  return out;
}

// Wrap plain Track rows (from /sections/recent-played, /favorites, etc.) as audio
// leaf nodes so they render and play through the unified MediaRow/MediaGrid.
export function tracksToNodes(tracks: Track[]): MediaNode[] {
  return tracks.map((t) => ({
    kind: 'leaf' as const,
    id: t.id,
    title: t.title,
    subtitle: t.artist_name,
    cover: t.album_id,
    media: 'audio' as const,
    track: t,
  }));
}
