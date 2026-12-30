package config

import (
	"slices"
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

func TestTrustedProxies(t *testing.T) {
	for name, tc := range map[string]struct {
		strategy, proxies string
		want              []string
	}{
		"nobody by default":            {"", "10.0.0.5", nil},
		"nobody when turned off":       {"none", "", nil},
		"private networks":             {"framework", "", splitList(privateNetworks)},
		"what the operator has listed": {"framework", "10.0.0.5, 2001:db8::/32", []string{"10.0.0.5", "2001:db8::/32"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SERVER_FORWARD_HEADERS_STRATEGY", tc.strategy)
			t.Setenv("SERVER_TRUSTED_PROXIES", tc.proxies)
			got, err := trustedProxies()
			if err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("trustedProxies = %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}

func TestLoadRefusesInvalidSettings(t *testing.T) {
	for name, value := range map[string]string{
		"SPRING_DATASOURCE_PASSWORD": "",
		"JWT_ACCESS_TOKEN_TTL":       "P",
		"LOGIN_LOCKOUT":              "soon",
		"LOGIN_MAX_FAILURES":         "0",
		"REGISTRATION_ENABLED":       "maybe",
		"SERVER_TRUSTED_PROXIES":     "my-proxy",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SPRING_DATASOURCE_PASSWORD", "test-only")
			t.Setenv("SERVER_FORWARD_HEADERS_STRATEGY", "framework")
			t.Setenv(name, value)
			if _, err := Load(); err == nil {
				t.Errorf("Load accepted %s=%q", name, value)
			}
		})
	}
}
