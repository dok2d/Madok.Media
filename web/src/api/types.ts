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

export interface ArtistRef {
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
