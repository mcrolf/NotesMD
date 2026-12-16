// Package config reads the same environment variables as the Spring Boot API, so both share notes-app/.env.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Config holds operator settings. Defaults match the Spring Boot application.yml.
type Config struct {
	DatabaseURL         string
	JWTSecret           string
	JWTIssuer           string
	AccessTokenTTL      time.Duration
	RegistrationEnabled bool
	LoginMaxFailures    int
	LoginLockout        time.Duration
	AllowedOrigins      []string
	TrustForwardedFor   bool
	ListenAddress       string
}

// Load reads the environment and reports every invalid setting at once.
func Load() (Config, error) {
	databaseURL, urlErr := databaseURL()
	ttl, ttlErr := durationSetting("JWT_ACCESS_TOKEN_TTL", 7*24*time.Hour)
	lockout, lockoutErr := durationSetting("LOGIN_LOCKOUT", 15*time.Minute)
	registration, registrationErr := strconv.ParseBool(setting("REGISTRATION_ENABLED", "true"))
	maxFailures, failuresErr := strconv.Atoi(setting("LOGIN_MAX_FAILURES", "5"))
	if failuresErr == nil && maxFailures < 1 {
		failuresErr = errors.New("LOGIN_MAX_FAILURES must be at least 1")
	}
	if err := errors.Join(urlErr, ttlErr, lockoutErr, registrationErr, failuresErr); err != nil {
		return Config{}, fmt.Errorf("load configuration: %w", err)
	}
	return Config{
		DatabaseURL:         databaseURL,
		JWTSecret:           os.Getenv("JWT_SECRET"),
		JWTIssuer:           setting("JWT_ISSUER", "notesmd-api"),
		AccessTokenTTL:      ttl,
		RegistrationEnabled: registration,
		LoginMaxFailures:    maxFailures,
		LoginLockout:        lockout,
		AllowedOrigins:      splitList(setting("CORS_ALLOWED_ORIGINS", "http://localhost:5173,app://notesmd,null")),
		TrustForwardedFor:   setting("SERVER_FORWARD_HEADERS_STRATEGY", "none") != "none",
		ListenAddress:       ":" + setting("SERVER_PORT", "8080"),
	}, nil
}

// databaseURL turns the JDBC URL and separate credentials into one PostgreSQL URL.
func databaseURL() (string, error) {
	jdbcURL := setting("SPRING_DATASOURCE_URL", "jdbc:postgresql://127.0.0.1:5432/notesMD")
	parsed, err := url.Parse(strings.TrimPrefix(jdbcURL, "jdbc:"))
	if err != nil || parsed.Scheme != "postgresql" {
		return "", errors.New("SPRING_DATASOURCE_URL must look like jdbc:postgresql://host:5432/database")
	}
	password := os.Getenv("SPRING_DATASOURCE_PASSWORD")
	if password == "" {
		return "", errors.New("SPRING_DATASOURCE_PASSWORD is required")
	}
	parsed.User = url.UserPassword(setting("SPRING_DATASOURCE_USERNAME", "notes"), password)
	return parsed.String(), nil
}

// isoDuration matches the ISO-8601 durations documented in .env.example, such as P7D and PT15M.
var isoDuration = regexp.MustCompile(`^P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)

func durationSetting(name string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	var total time.Duration
	if parts := isoDuration.FindStringSubmatch(value); parts != nil {
		for i, unit := range []time.Duration{24 * time.Hour, time.Hour, time.Minute, time.Second} {
			count, _ := strconv.Atoi(parts[i+1])
			total += time.Duration(count) * unit
		}
	}
	if total <= 0 {
		return 0, fmt.Errorf("%s must be a positive ISO-8601 duration such as P7D or PT15M", name)
	}
	return total, nil
}

func setting(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func splitList(commaSeparated string) []string {
	var items []string
	for item := range strings.SplitSeq(commaSeparated, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}
