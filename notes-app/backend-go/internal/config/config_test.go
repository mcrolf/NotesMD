package config

import (
	"testing"
	"time"
)

func TestLoadReadsTheSpringBootSettings(t *testing.T) {
	t.Setenv("SPRING_DATASOURCE_URL", "jdbc:postgresql://postgres:5432/notesMD")
	t.Setenv("SPRING_DATASOURCE_USERNAME", "notes")
	t.Setenv("SPRING_DATASOURCE_PASSWORD", "p@ss/word")
	t.Setenv("JWT_ACCESS_TOKEN_TTL", "P1DT2H")
	t.Setenv("LOGIN_LOCKOUT", "PT90S")
	t.Setenv("CORS_ALLOWED_ORIGINS", "app://notesmd, null,")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if want := "postgresql://notes:p%40ss%2Fword@postgres:5432/notesMD"; cfg.DatabaseURL != want {
		t.Errorf("DatabaseURL = %q, want %q", cfg.DatabaseURL, want)
	}
	if cfg.AccessTokenTTL != 26*time.Hour || cfg.LoginLockout != 90*time.Second {
		t.Errorf("durations = %s, %s", cfg.AccessTokenTTL, cfg.LoginLockout)
	}
	if len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[1] != "null" {
		t.Errorf("AllowedOrigins = %q", cfg.AllowedOrigins)
	}
}

func TestLoadRefusesInvalidSettings(t *testing.T) {
	for name, value := range map[string]string{
		"SPRING_DATASOURCE_PASSWORD": "",
		"JWT_ACCESS_TOKEN_TTL":       "P",
		"LOGIN_LOCKOUT":              "soon",
		"LOGIN_MAX_FAILURES":         "0",
		"REGISTRATION_ENABLED":       "maybe",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SPRING_DATASOURCE_PASSWORD", "test-only")
			t.Setenv(name, value)
			if _, err := Load(); err == nil {
				t.Errorf("Load accepted %s=%q", name, value)
			}
		})
	}
}
