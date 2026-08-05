package catalog

import (
	"net/http"

	"github.com/dok/madok-media/internal/auth"
	"github.com/go-chi/chi/v5"
)

// userID extracts the authenticated user id (catalog routes run behind RequireAuth).
func userID(r *http.Request) string {
	id, _ := auth.UserFromContext(r.Context())
	return id
}

// Routes registers all catalog endpoints. The caller wraps them with auth
// middleware so every endpoint requires a valid session.
func (s *Store) Routes(r chi.Router) {
	r.Get("/api/v1/artists", s.listArtists)
	r.Get("/api/v1/artists/{id}", s.getArtist)
	r.Get("/api/v1/artists/{id}/similar", s.similarArtists)
	r.Get("/api/v1/artists/{id}/tracks", s.artistTracks)
	r.Get("/api/v1/artists/{id}/albums", s.artistAlbums)
	r.Get("/api/v1/albums", s.listAlbums)
	r.Get("/api/v1/albums/{id}", s.getAlbum)
	r.Get("/api/v1/tracks", s.listTracks)
	r.Get("/api/v1/tracks/{id}", s.getTrack)
	r.Get("/api/v1/genres", s.listGenres)
	r.Get("/api/v1/genres/map", s.genreMap)
	r.Get("/api/v1/genres/{id}", s.getGenre)
	r.Get("/api/v1/genres/{id}/tracks", s.genreTracks)
	r.Get("/api/v1/catalog/facets", s.catalogFacets)

	r.Get("/api/v1/movies", s.listMovies)
	r.Get("/api/v1/music/videos", s.listMusicVideos)
	r.Get("/api/v1/web/channels", s.listWebChannels)
	r.Get("/api/v1/web/videos", s.listWebVideos)
	r.Get("/api/v1/movies/{id}", s.getMovie)
	r.Get("/api/v1/series", s.listSeries)
	r.Get("/api/v1/series/{id}", s.getSeries)
	r.Get("/api/v1/series/{id}/seasons/{number}", s.getSeason)
	r.Get("/api/v1/episodes/{id}", s.getEpisode)

	r.Get("/api/v1/favorites/tracks", s.listFavorites)
	r.Get("/api/v1/favorites/tracks/{id}", s.checkFavorite)
	r.Post("/api/v1/favorites/tracks/{id}", s.addFavorite)
	r.Delete("/api/v1/favorites/tracks/{id}", s.removeFavorite)
	arCheck, arAdd, arDel := s.entityFavorite("favorite_artists", "artist_id")
	r.Get("/api/v1/favorites/artists", s.listFavoriteArtists)
	r.Get("/api/v1/favorites/artists/{id}", arCheck)
	r.Post("/api/v1/favorites/artists/{id}", arAdd)
	r.Delete("/api/v1/favorites/artists/{id}", arDel)
	alCheck, alAdd, alDel := s.entityFavorite("favorite_albums", "album_id")
	r.Get("/api/v1/favorites/albums", s.listFavoriteAlbums)
	r.Get("/api/v1/favorites/albums/{id}", alCheck)
	r.Post("/api/v1/favorites/albums/{id}", alAdd)
	r.Delete("/api/v1/favorites/albums/{id}", alDel)
	r.Get("/api/v1/dislikes/tracks", s.listDislikes)
	r.Post("/api/v1/dislikes/tracks/{id}", s.addDislike)
	r.Delete("/api/v1/dislikes/tracks/{id}", s.removeDislike)

	r.Get("/api/v1/search", s.search)
	r.Get("/api/v1/search/suggest", s.suggest)

	r.Get("/api/v1/music/home", s.musicHome)
	r.Get("/api/v1/music/discover", s.musicDiscover)
	r.Get("/api/v1/video/franchises/{id}", s.getFranchise)
	r.Get("/api/v1/video/continue", s.videoContinue)
	r.Get("/api/v1/video/watch-later", s.watchLaterList)
	r.Post("/api/v1/video/watch-later", s.watchLaterAdd)
	r.Delete("/api/v1/video/watch-later/{kind}/{id}", s.watchLaterRemove)
	r.Get("/api/v1/tracks/{id}/lyrics", s.trackLyrics)
	r.Get("/api/v1/tracks/{id}/similar", s.trackSimilar)
	r.Get("/api/v1/eq/autoeq", s.autoeqSearch)
	r.Post("/api/v1/wave/next", s.waveNext)
	r.Get("/api/v1/music/wrapped", s.getWrapped)
	r.Post("/api/v1/music/wrapped/save", s.saveWrapped)
	r.Get("/api/v1/radio", s.listRadio)
	r.Post("/api/v1/radio/{id}/favorite", s.favoriteRadio)
	r.Delete("/api/v1/radio/{id}/favorite", s.unfavoriteRadio)
	r.Get("/api/v1/radio/{id}/now-playing", s.radioNowPlaying)
	r.Get("/api/v1/sections", s.listSections)
	r.Get("/api/v1/sections/{id}", s.getSection)
	r.Get("/api/v1/video/home", s.videoHome)
	r.Get("/api/v1/containers/{id}", s.getContainer)
	r.Get("/api/v1/items/{id}", s.getItem)
	r.Get("/api/v1/sections/recent-added", s.sectionRecentAdded)
	r.Get("/api/v1/sections/recent-played", s.sectionRecentPlayed)
	r.Get("/api/v1/sections/most-played", s.sectionMostPlayed)
	r.Get("/api/v1/sections/random", s.sectionRandom)
}
