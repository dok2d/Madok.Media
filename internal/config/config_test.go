package config

import (
	"os"
	"testing"
)

func TestLoad_DefaultValues(t *testing.T) {
	// Clear env vars that might interfere
	for _, key := range []string{"LISTEN_ADDR", "DATABASE_URL", "LOG_LEVEL",
		"MEDIA_AUDIO_ROOT", "MEDIA_VIDEO_ROOT", "SCAN_INTERVAL",
		"SESSION_COOKIE_SECRET", "TLS_TRUSTED_PROXIES"} {
		os.Unsetenv(key)
	}

	cfg := Load()

	if cfg.ListenAddr != ":8080" {
		t.Errorf("ListenAddr = %q, want :8080", cfg.ListenAddr)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want info", cfg.LogLevel)
	}
	if cfg.MediaAudioRoot != "/opt/media/audio" {
		t.Errorf("MediaAudioRoot = %q, want /opt/media/audio", cfg.MediaAudioRoot)
	}
	if cfg.MediaVideoRoot != "/opt/media/video" {
		t.Errorf("MediaVideoRoot = %q, want /opt/media/video", cfg.MediaVideoRoot)
	}
}

func TestLoad_EnvOverrides(t *testing.T) {
	os.Setenv("LISTEN_ADDR", ":9090")
	os.Setenv("LOG_LEVEL", "debug")
	os.Setenv("SCAN_INTERVAL", "30m")
	defer func() {
		os.Unsetenv("LISTEN_ADDR")
		os.Unsetenv("LOG_LEVEL")
		os.Unsetenv("SCAN_INTERVAL")
	}()

	cfg := Load()

	if cfg.ListenAddr != ":9090" {
		t.Errorf("ListenAddr = %q, want :9090", cfg.ListenAddr)
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q, want debug", cfg.LogLevel)
	}
}
