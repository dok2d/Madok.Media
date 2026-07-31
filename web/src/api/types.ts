// Hand-maintained DTOs mirroring the Go API (stage 05).

export interface User {
  id: string;
  username: string;
  role: 'admin' | 'user';
  is_active: boolean;
  created_at: string;
  has_avatar?: boolean;
}

export interface RadioStation {
  id: string;
  name: string;
  stream_url: string;
  created_at: string;
  favorite?: boolean;
}

export interface Section {
  id: string;
  name: string;
  domain: 'music' | 'video';
  display_type: 'grid' | 'list' | 'tiles' | 'table_preview';
  content_type: 'generic' | 'series' | 'clips';
  parser?: 'flat' | 'movie' | 'series' | 'channel';
  auto_advance: boolean;
  shuffle: boolean;
  is_builtin: boolean;
  show_on_home?: boolean;
  position: number;
  item_count: number;
  latest_added?: string;
}

export interface VideoContainer {
  id: string;
  parent_id?: string;
  level: number;
  label?: string;
  title: string;
  ordinal: number;
  cover_id?: string;
}

export interface VideoItem {
  id: string;
  container_id?: string;
  title: string;
  ordinal: number;
  year?: number;
  duration_seconds?: number;
  poster_path?: string;
  description?: string;
}

// Unified presentation model (mirrors internal/catalog/nodes.go). A MediaNode is
// a "group" (drill-in: video container or audio folder) or a "leaf" (play/open:
// audio track or video item). One component renders any section regardless of
// domain; the leaf click is the only domain-specific seam.
export interface MediaNode {
  kind: 'group' | 'leaf';
  id?: string;
  title: string;
  subtitle?: string;
  cover?: string; // cover-store id
  year?: number;
  count?: number; // group child count
  target?: 'container' | 'item' | 'section' | 'franchise';
  media?: 'audio' | 'video';
  track?: Track; // audio leaf payload (for the queue)
  children?: NodeSet; // audio group: inlined folder contents
  section_id?: string; // 'section'-target group: link into this section
}

export interface NodeSet {
  groups: MediaNode[];
  leaves: MediaNode[];
}

export interface SectionContent {
  section?: Section;
  container?: VideoContainer;
  title: string;
  display: 'grid' | 'list' | 'tiles' | 'table_preview';
  breadcrumb?: VideoContainer[];
  groups: MediaNode[];
  leaves: MediaNode[];
  resume?: ResumeInfo; // continue-watching pointer within a container subtree
}

export interface ResumeInfo {
  item_id: string;
  title: string;
  season?: string;
  position_seconds: number;
  duration_seconds?: number;
}

export interface HomeBlock {
  section: Section;
  nodes: MediaNode[];
}

export interface ArtistRef {
  id: string;
  name: string;
}

export interface Genre {
  id: string;
  name: string;
}

export interface Track {
  id: string;
  title: string;
  artist_id?: string;
  artist_name?: string;
  artists?: ArtistRef[];
  album_id?: string;
  album_title?: string;
  track_no?: number;
  disc_no?: number;
  year?: number;
  duration_seconds?: number;
  bpm?: number;
  replaygain_track?: number;
  replaygain_album?: number;
  danceability?: number;
  music_key?: string;
  music_scale?: string;
  ml_tags?: Record<string, number>;
  has_lyrics?: boolean;
  favorite?: boolean;
}

export interface Album {
  id: string;
  title: string;
  artist_id?: string;
  artist_name?: string;
  artists?: ArtistRef[];
  year?: number;
  description?: string;
  cover_path?: string;
}

export interface Artist {
  id: string;
  name: string;
  sort_name?: string;
  bio?: string;
  album_count?: number;
  track_count?: number;
  cover_album_id?: string;
  has_image?: boolean;
}

export interface Movie {
  id: string;
  title: string;
  year?: number;
  description?: string;
  poster_path?: string;
  duration_seconds?: number;
}

export interface Series {
  id: string;
  title: string;
  description?: string;
  poster_path?: string;
}

export interface ListResponse<T> {
  data: T[];
  total: number;
  limit: number;
  offset: number;
}

export interface UserSettings {
  theme: 'light' | 'dark' | 'system';
  audio_lang_priority: string[];
  playback_mode: string;
  crossfade_seconds: number;
}
