package config

import (
	"os"
	"runtime"
	"strconv"
	"time"
)

// Config holds all application configuration parameters.
type Config struct {
	ListenAddr          string        `mapstructure:"listen_addr"`
	DatabaseURL         string        `mapstructure:"database_url"`
	LogLevel            string        `mapstructure:"log_level"`
	MediaAudioRoot      string        `mapstructure:"media_audio_root"`
	MediaVideoRoot      string        `mapstructure:"media_video_root"`
	ScanInterval        time.Duration `mapstructure:"scan_interval"`
	ScanWorkers         int           `mapstructure:"scan_workers"`
	InotifyEnabled      bool          `mapstructure:"inotify_enabled"`
	SessionTTL          time.Duration `mapstructure:"session_ttl"`
	SessionCookieSecret string        `mapstructure:"session_cookie_secret"`
	SessionCookieSecure bool          `mapstructure:"session_cookie_secure"`
	TLSTrustedProxies   []string      `mapstructure:"tls_trusted_proxies"`
	CORSAllowedOrigins  []string      `mapstructure:"cors_allowed_origins"`

	// Rate limiting (per-IP, per-minute).
	AuthRateLimit       int           `mapstructure:"auth_rate_limit"`       // /api/v1/auth/* requests per IP per minute
	AuthRateBurst       int           `mapstructure:"auth_rate_burst"`       // burst allowance above AuthRateLimit
	APIRateLimit        int           `mapstructure:"api_rate_limit"`        // general /api/* requests per IP per minute
	AccountLockMax      int           `mapstructure:"account_lock_max"`      // failed logins before lockout
	AccountLockDuration time.Duration `mapstructure:"account_lock_duration"` // lockout duration

	// Metadata enrichment (stage 04).
	CoversDir        string        `mapstructure:"covers_dir"`
	TagBackupDir     string        `mapstructure:"tag_backup_dir"`
	EssentiaBin      string        `mapstructure:"essentia_bin"`
	BPMWorkers       int           `mapstructure:"bpm_workers"`
	TMDBAPIKey       string        `mapstructure:"tmdb_api_key"`
	MetadataInterval time.Duration `mapstructure:"metadata_interval"`
	MetadataEnabled  bool          `mapstructure:"metadata_enabled"`

	// Streaming (stage 06).
	HLSDir         string        `mapstructure:"hls_dir"`
	ThumbnailsDir  string        `mapstructure:"thumbnails_dir"`
	HLSIdleTimeout time.Duration `mapstructure:"hls_idle_timeout"`

	// Frontend (stage 07).
	WebDir string `mapstructure:"web_dir"`

	// Last.fm (stage 14).
	LastfmAPIKey    string `mapstructure:"lastfm_api_key"`
	LastfmAPISecret string `mapstructure:"lastfm_api_secret"`

	// Operations (stage 16).
	LogFormat       string        `mapstructure:"log_format"`
	MetricsToken    string        `mapstructure:"metrics_token"`
	ShutdownTimeout time.Duration `mapstructure:"shutdown_timeout"`
}

func Load() *Config {
	scanWorkers, _ := strconv.Atoi(os.Getenv("SCAN_WORKERS"))
	if scanWorkers <= 0 {
		scanWorkers = runtime.NumCPU()
	}

	c := &Config{
		ListenAddr:          envOr("LISTEN_ADDR", ":8080"),
		DatabaseURL:         envOr("DATABASE_URL", "postgres://appuser:apppass@db:5432/streaming_media?sslmode=disable"),
		LogLevel:            envOr("LOG_LEVEL", "info"),
		MediaAudioRoot:      envOr("MEDIA_AUDIO_ROOT", "/opt/media/audio"),
		MediaVideoRoot:      envOr("MEDIA_VIDEO_ROOT", "/opt/media/video"),
		ScanInterval:        parseDuration(envOr("SCAN_INTERVAL", "1h")),
		ScanWorkers:         scanWorkers,
		InotifyEnabled:      os.Getenv("INOTIFY_ENABLED") == "true",
		SessionTTL:          parseDuration(envOr("SESSION_TTL", "720h")), // default 30 days
		SessionCookieSecret: envOr("SESSION_COOKIE_SECRET", ""),
		// Secure cookies require HTTPS; browsers drop them over plain HTTP. Default
		// on (secure), set SESSION_COOKIE_SECURE=false for an internal HTTP-only deploy.
		SessionCookieSecure: os.Getenv("SESSION_COOKIE_SECURE") != "false",
		TLSTrustedProxies:   splitCSV(envOr("TLS_TRUSTED_PROXIES", "")),
		CORSAllowedOrigins:  splitCSV(envOr("CORS_ALLOWED_ORIGINS", "")),
		AuthRateLimit:       envInt("AUTH_RATE_LIMIT", 10),
		AuthRateBurst:       envInt("AUTH_RATE_BURST", 5),
		APIRateLimit:        envInt("API_RATE_LIMIT", 600),
		AccountLockMax:      envInt("ACCOUNT_LOCK_MAX", 5),
		AccountLockDuration: parseDuration(envOr("ACCOUNT_LOCK_DURATION", "15m")),

		CoversDir:        envOr("COVERS_DIR", "/var/cache/covers"),
		TagBackupDir:     envOr("TAGWRITE_BACKUP_DIR", ""),
		EssentiaBin:      envOr("ESSENTIA_BIN", "essentia_streaming_extractor_music"),
		BPMWorkers:       envInt("BPM_WORKERS", 2),
		TMDBAPIKey:       envOr("TMDB_API_KEY", ""),
		MetadataInterval: parseDuration(envOr("METADATA_INTERVAL", "6h")),
		MetadataEnabled:  os.Getenv("METADATA_ENABLED") == "true",

		HLSDir:         envOr("HLS_DIR", "/tmp/hls"),
		ThumbnailsDir:  envOr("THUMBNAILS_DIR", "/var/cache/thumbnails"),
		HLSIdleTimeout: parseDuration(envOr("HLS_IDLE_TIMEOUT", "5m")),

		WebDir: envOr("WEB_DIR", "./web/dist"),

		LastfmAPIKey:    envOr("LASTFM_API_KEY", ""),
		LastfmAPISecret: envOr("LASTFM_API_SECRET", ""),

		LogFormat:       envOr("LOG_FORMAT", "json"),
		MetricsToken:    envOr("METRICS_TOKEN", ""),
		ShutdownTimeout: parseDuration(envOr("SHUTDOWN_TIMEOUT", "30s")),
	}
	return c
}

func envInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func envOr(key, fallback string) string {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	return v
}

func parseDuration(s string) time.Duration {
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0
	}
	return d
}

func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	result := make([]string, 0)
	for _, v := range split(s, ',') {
		v = strip(v)
		if v != "" {
			result = append(result, v)
		}
	}
	return result
}

// Minimal split/strip to avoid importing strings.
func split(s string, sep rune) []string {
	var parts []string
	cur := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || rune(s[i]) == sep {
			parts = append(parts, s[cur:i])
			cur = i + 1
		}
	}
	return parts
}

func strip(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}
