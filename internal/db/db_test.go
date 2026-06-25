package db

import (
	"os"
	"testing"
)

func TestEnvOr(t *testing.T) {
	tests := []struct {
		name     string
		key      string
		fallback string
		setVal   string
		want     string
	}{
		{"set non-empty", "TEST_DB_OR_A", "fallback", "actual", "actual"},
		{"empty value", "TEST_DB_OR_B", "fallback", "", "fallback"},
		{"unset key", "TEST_DB_OR_C", "fallback", "", "fallback"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setVal != "" {
				os.Setenv(tt.key, tt.setVal)
				defer os.Unsetenv(tt.key)
			} else {
				os.Unsetenv(tt.key)
			}
			got := envOr(tt.key, tt.fallback)
			if got != tt.want {
				t.Errorf("envOr(%q, %q) = %q; want %q", tt.key, tt.fallback, got, tt.want)
			}
		})
	}
}

func TestEnvInt(t *testing.T) {
	tests := []struct {
		name     string
		key      string
		fallback int
		setVal   string
		want     int
	}{
		{"valid positive", "TEST_DB_INT_A", 10, "25", 25},
		{"zero falls back", "TEST_DB_INT_B", 42, "0", 42},
		{"negative falls back", "TEST_DB_INT_C", 42, "-1", 42},
		{"empty falls back", "TEST_DB_INT_D", 99, "", 99},
		{"non-numeric falls back", "TEST_DB_INT_E", 7, "abc", 7},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setVal != "" {
				os.Setenv(tt.key, tt.setVal)
				defer os.Unsetenv(tt.key)
			} else {
				os.Unsetenv(tt.key)
			}
			got := envInt(tt.key, tt.fallback)
			if got != tt.want {
				t.Errorf("envInt(%q, %d) = %d; want %d", tt.key, tt.fallback, got, tt.want)
			}
		})
	}
}

