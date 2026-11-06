package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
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
	DBBackupDir      string        `mapstructure:"db_backup_dir"` // pg_dump sidecar output (read-only)
	AubioTrackBin    string        `mapstructure:"aubiotrack_bin"`
	BPMWorkers       int           `mapstructure:"bpm_workers"`
	EssentiaBin      string        `mapstructure:"essentia_bin"`
	EssentiaWorkers  int           `mapstructure:"essentia_workers"`
	MLBin            string        `mapstructure:"ml_bin"`
	MLWorkers        int           `mapstructure:"ml_workers"`
	TMDBAPIKey       string        `mapstructure:"tmdb_api_key"`
	MetadataInterval time.Duration `mapstructure:"metadata_interval"`
	MetadataEnabled  bool          `mapstructure:"metadata_enabled"`
	// TagWriteAutoGenre lets the background enricher write the MusicBrainz genre
	// INTO library files. Off by default: the match is a fuzzy limit=1 guess and
	// originals are sacred; it also requires TagBackupDir.
	TagWriteAutoGenre bool `mapstructure:"tagwrite_auto_genre"`

	// Streaming (stage 06).
	HLSDir         string        `mapstructure:"hls_dir"`
	ThumbnailsDir  string        `mapstructure:"thumbnails_dir"`
	HLSIdleTimeout time.Duration `mapstructure:"hls_idle_timeout"`

	// Frontend (stage 07).
	WebDir string `mapstructure:"web_dir"`
	// AndroidAPKPath — файл приложения для кнопки «Скачать приложение»
	// на сайте; пустой/отсутствующий файл — кнопка не показывается.
	AndroidAPKPath string `mapstructure:"android_apk_path"`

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
		DBBackupDir:      envOr("DB_BACKUP_DIR", "/backups"),
		AubioTrackBin:    envOr("AUBIOTRACK_BIN", "aubiotrack"),
		BPMWorkers:       envInt("BPM_WORKERS", 2),
		EssentiaBin:      envOr("ESSENTIA_BIN", "essentia_streaming_extractor_music"),
		EssentiaWorkers:  envInt("ESSENTIA_WORKERS", 1),
		MLBin:            envOr("ML_BIN", "madok-ml-analyze"),
		MLWorkers:        envInt("ML_WORKERS", 1),
		TMDBAPIKey:       envOr("TMDB_API_KEY", ""),
		MetadataInterval: parseDuration(envOr("METADATA_INTERVAL", "6h")),
		MetadataEnabled:  os.Getenv("METADATA_ENABLED") == "true",
		TagWriteAutoGenre: os.Getenv("TAGWRITE_AUTO_GENRE") == "true",

		HLSDir:         envOr("HLS_DIR", "/tmp/hls"),
		ThumbnailsDir:  envOr("THUMBNAILS_DIR", "/var/cache/thumbnails"),
		HLSIdleTimeout: parseDuration(envOr("HLS_IDLE_TIMEOUT", "5m")),

		WebDir:         envOr("WEB_DIR", "./web/dist"),
		AndroidAPKPath: envOr("ANDROID_APK_PATH", "/opt/app/madok.apk"),

		LastfmAPIKey:    envOr("LASTFM_API_KEY", ""),
		LastfmAPISecret: envOr("LASTFM_API_SECRET", ""),

		LogFormat:       envOr("LOG_FORMAT", "json"),
		MetricsToken:    envOr("METRICS_TOKEN", ""),
		ShutdownTimeout: parseDuration(envOr("SHUTDOWN_TIMEOUT", "30s")),
	}
	return c
}

// Validate enforces security-critical invariants at startup. Returns a warning
// string (non-fatal, e.g. an auto-generated ephemeral secret) or an error that
// must abort the boot.
func (c *Config) Validate() (warn string, err error) {
	switch {
	case c.SessionCookieSecret == "":
		// An empty HMAC key makes streaming tokens forgeable by anyone (the MAC
		// is HMAC(key="", …)). Rather than serve media to the whole internet on a
		// misconfigured deploy, generate a strong ephemeral key. It won't survive
		// a restart or work across replicas — operators MUST set it in prod.
		b := make([]byte, 32)
		if _, e := rand.Read(b); e != nil {
			return "", fmt.Errorf("generate ephemeral session secret: %w", e)
		}
		c.SessionCookieSecret = hex.EncodeToString(b)
		warn = "SESSION_COOKIE_SECRET is not set — generated an EPHEMERAL secret. " +
			"Streaming tokens and Last.fm-token encryption will break on restart and across replicas. Set it in production."
	case len(c.SessionCookieSecret) < 32:
		return "", fmt.Errorf("SESSION_COOKIE_SECRET is too short (%d chars); use at least 32", len(c.SessionCookieSecret))
	}
	return warn, nil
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
