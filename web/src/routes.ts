import type { ComponentType } from 'svelte';
import Login from './routes/Login.svelte';
import Register from './routes/Register.svelte';
import Home from './routes/Home.svelte';
import Music from './routes/Music.svelte';
import Wrapped from './routes/Wrapped.svelte';
import Artists from './routes/Artists.svelte';
import ArtistDetail from './routes/ArtistDetail.svelte';
import ArtistTracks from './routes/ArtistTracks.svelte';
import ArtistAlbums from './routes/ArtistAlbums.svelte';
import Albums from './routes/Albums.svelte';
import AlbumDetail from './routes/AlbumDetail.svelte';
import Genres from './routes/Genres.svelte';
import GenreDetail from './routes/GenreDetail.svelte';
import Tracks from './routes/Tracks.svelte';
import MusicVideos from './routes/MusicVideos.svelte';
import Radio from './routes/Radio.svelte';
import PlaylistOfDay from './routes/PlaylistOfDay.svelte';
import Queue from './routes/Queue.svelte';
import Video from './routes/Video.svelte';
import Movies from './routes/Movies.svelte';
import MovieDetail from './routes/MovieDetail.svelte';
import FranchiseDetail from './routes/FranchiseDetail.svelte';
import VideoContinue from './routes/VideoContinue.svelte';
import VideoWatchLater from './routes/VideoWatchLater.svelte';
import SeriesList from './routes/SeriesList.svelte';
import WebChannels from './routes/WebChannels.svelte';
import WebChannel from './routes/WebChannel.svelte';
import SeriesDetail from './routes/SeriesDetail.svelte';
import EpisodeDetail from './routes/EpisodeDetail.svelte';
import SectionView from './routes/SectionView.svelte';
import ContainerView from './routes/ContainerView.svelte';
import ItemDetail from './routes/ItemDetail.svelte';
import Search from './routes/Search.svelte';
import Favorites from './routes/Favorites.svelte';
import History from './routes/History.svelte';
import Dislikes from './routes/Dislikes.svelte';
import Playlists from './routes/Playlists.svelte';
import SmartBuilder from './routes/SmartBuilder.svelte';
import PlaylistDetail from './routes/PlaylistDetail.svelte';
import Profile from './routes/Profile.svelte';
import Admin from './routes/Admin.svelte';
import AdminUsers from './routes/AdminUsers.svelte';
import AdminBackups from './routes/AdminBackups.svelte';
import AdminConvert from './routes/AdminConvert.svelte';
import AdminInvites from './routes/AdminInvites.svelte';
import AdminScanner from './routes/AdminScanner.svelte';
import AdminSections from './routes/AdminSections.svelte';
import AdminUnidentified from './routes/AdminUnidentified.svelte';
import AdminDuplicates from './routes/AdminDuplicates.svelte';
import NotFound from './routes/NotFound.svelte';

export const routes: Record<string, ComponentType> = {
  '/': Home,
  '/login': Login,
  '/register': Register,
  '/music': Music,
  '/music/wrapped': Wrapped,
  '/music/artists': Artists,
  '/music/artists/:id': ArtistDetail,
  '/music/artists/:id/tracks': ArtistTracks,
  '/music/artists/:id/albums': ArtistAlbums,
  '/music/albums': Albums,
  '/music/albums/:id': AlbumDetail,
  '/music/genres': Genres,
  '/music/genres/:id': GenreDetail,
  '/music/tracks': Tracks,
  '/music/videos': MusicVideos,
  '/music/sections/:id': SectionView,
  '/music/radio': Radio,
  '/music/playlist-of-day': PlaylistOfDay,
  '/queue': Queue,
  '/video': Video,
  '/video/movies': Movies,
  '/video/movies/:id': MovieDetail,
  '/video/franchises/:id': FranchiseDetail,
  '/video/continue': VideoContinue,
  '/video/watch-later': VideoWatchLater,
  '/video/series': SeriesList,
  '/video/web': WebChannels,
  '/video/web/:channel': WebChannel,
  '/video/series/:id': SeriesDetail,
  '/video/episodes/:id': EpisodeDetail,
  '/video/sections/:id': SectionView,
  '/video/containers/:id': ContainerView,
  '/video/items/:id': ItemDetail,
  '/search': Search,
  '/favorites/tracks': Favorites,
  '/history': History,
  '/dislikes/tracks': Dislikes,
  '/playlists': Playlists,
  '/playlists/new-smart': SmartBuilder,
  '/playlists/:id': PlaylistDetail,
  '/profile': Profile,
  '/admin': Admin,
  '/admin/users': AdminUsers,
  '/admin/backups': AdminBackups,
  '/admin/convert': AdminConvert,
  '/admin/invites': AdminInvites,
  '/admin/scanner': AdminScanner,
  '/admin/sections': AdminSections,
  '/admin/unidentified': AdminUnidentified,
  '/admin/duplicates': AdminDuplicates,
  '*': NotFound,
};
