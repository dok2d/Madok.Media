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
	SessionCookieSecret string        `mapstructure:"session_cookie_secret"`
	TLSTrustedProxies   []string      `mapstructure:"tls_trusted_proxies"`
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
		SessionCookieSecret: envOr("SESSION_COOKIE_SECRET", ""),
		TLSTrustedProxies:   splitCSV(envOr("TLS_TRUSTED_PROXIES", "")),
	}
	return c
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
