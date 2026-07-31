package catalog

import "time"

type Artist struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	SortName  *string   `json:"sort_name,omitempty"`
	Bio       *string   `json:"bio,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// List-view extras (cards): counts + a representative album for artwork.
	AlbumCount   int     `json:"album_count,omitempty"`
	TrackCount   int     `json:"track_count,omitempty"`
	CoverAlbumID *string `json:"cover_album_id,omitempty"`
	// HasImage: a fetched portrait exists in the cover cache under the artist id.
	HasImage bool `json:"has_image,omitempty"`
}

// ArtistRef is a lightweight artist reference used in multi-artist lists.
type ArtistRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Album struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	ArtistID    *string     `json:"artist_id,omitempty"`
	ArtistName  *string     `json:"artist_name,omitempty"`
	Artists     []ArtistRef `json:"artists,omitempty"`
	Year        *int        `json:"year,omitempty"`
	GenreID     *string     `json:"genre_id,omitempty"`
	CoverPath   *string     `json:"cover_path,omitempty"`
	Description *string     `json:"description,omitempty"`
	CreatedAt   time.Time   `json:"created_at"`
}

type Track struct {
	ID              string      `json:"id"`
	Title           string      `json:"title"`
	ArtistID        *string     `json:"artist_id,omitempty"`
	ArtistName      *string     `json:"artist_name,omitempty"`
	Artists         []ArtistRef `json:"artists,omitempty"`
	AlbumID         *string     `json:"album_id,omitempty"`
	AlbumTitle      *string     `json:"album_title,omitempty"`
	TrackNo         *int        `json:"track_no,omitempty"`
	DiscNo          *int        `json:"disc_no,omitempty"`
	Year            *int        `json:"year,omitempty"`
	GenreID         *string     `json:"genre_id,omitempty"`
	DurationSeconds *float64    `json:"duration_seconds,omitempty"`
	Bitrate         *int        `json:"bitrate,omitempty"`
	Format          *string     `json:"format,omitempty"`
	BPM             *int        `json:"bpm,omitempty"`
	ReplayGainTrack *float64    `json:"replaygain_track,omitempty"`
	ReplayGainAlbum *float64    `json:"replaygain_album,omitempty"`
	Danceability    *float64    `json:"danceability,omitempty"`
	MusicKey        *string     `json:"music_key,omitempty"`
	MusicScale      *string     `json:"music_scale,omitempty"`
	// MLTags: авто-теги MusiCNN {тег: вероятность} — жанр/настроение трека
	// (питает подбор пресетов визуализатора и будущие фичи).
	MLTags map[string]float64 `json:"ml_tags,omitempty"`
	HasLyrics       bool        `json:"has_lyrics"`
	CreatedAt       time.Time   `json:"created_at"`
	// Favorite: залайкан ли трек текущим пользователем. Заполняется
	// batch-обогащением (markFavorites) после выборки — trackSelect не несёт
	// uid, а протаскивать его позиционным параметром во все ~19 запросов
	// хрупко.
	Favorite bool `json:"favorite"`
}

type Genre struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Movie struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	Year            *int      `json:"year,omitempty"`
	GenreID         *string   `json:"genre_id,omitempty"`
	DurationSeconds *float64  `json:"duration_seconds,omitempty"`
	Description     *string   `json:"description,omitempty"`
	PosterPath      *string   `json:"poster_path,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

type Series struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Description *string   `json:"description,omitempty"`
	PosterPath  *string   `json:"poster_path,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type Season struct {
	ID       string `json:"id"`
	SeriesID string `json:"series_id"`
	Number   int    `json:"number"`
}

type Episode struct {
	ID              string   `json:"id"`
	SeasonID        string   `json:"season_id"`
	Number          int      `json:"number"`
	Title           string   `json:"title"`
	DurationSeconds *float64 `json:"duration_seconds,omitempty"`
	Description     *string  `json:"description,omitempty"`
	ThumbnailPath   *string  `json:"thumbnail_path,omitempty"`
	Watched         bool     `json:"watched"`
	PositionSeconds float64  `json:"position_seconds"`
}
