package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

// Config holds validated runtime configuration for FinOS services.
type Config struct {
	AppEnv             string
	HTTPAddr           string
	CORSAllowedOrigins []string
	DatabaseURL        string
	MigrateDatabaseURL string
	DBConfirmHost      string
	EnvelopeMasterKey  []byte
	BlindIndexHMACKey  []byte
	JWTSigningKey      []byte
	JWTIssuer          string
	AccessTokenTTL     time.Duration
	RefreshTokenTTL    time.Duration
	S3Endpoint         string
	S3Bucket           string
	S3Region           string
}

// Load reads configuration from environment variables and validates security invariants.
func Load() (Config, error) {
	cfg := Config{
		AppEnv:             envOr("APP_ENV", "development"),
		HTTPAddr:           envOr("HTTP_ADDR", ":8080"),
		CORSAllowedOrigins: splitCSV(envOr("CORS_ALLOWED_ORIGINS", "http://localhost:3000")),
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		MigrateDatabaseURL: os.Getenv("MIGRATE_DATABASE_URL"),
		DBConfirmHost:      os.Getenv("DB_CONFIRM_HOST"),
		JWTIssuer:          envOr("JWT_ISSUER", "finos.local"),
		S3Endpoint:         envOr("S3_ENDPOINT", "http://localhost:9000"),
		S3Bucket:           envOr("S3_BUCKET", "finos-vault"),
		S3Region:           envOr("S3_REGION", "ap-south-1"),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}

	var err error
	if cfg.EnvelopeMasterKey, err = decode32ByteHex("ENVELOPE_MASTER_KEY_HEX"); err != nil {
		return Config{}, err
	}
	if cfg.BlindIndexHMACKey, err = decode32ByteHex("BLIND_INDEX_HMAC_KEY_HEX"); err != nil {
		return Config{}, err
	}
	if cfg.JWTSigningKey, err = decode32ByteHex("JWT_SIGNING_KEY_HEX"); err != nil {
		return Config{}, err
	}

	if cfg.AccessTokenTTL, err = durationOr("ACCESS_TOKEN_TTL", 15*time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.RefreshTokenTTL, err = durationOr("REFRESH_TOKEN_TTL", 7*24*time.Hour); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// EnforceDBConfirmHost prevents accidental migrations against remote/production databases.
func EnforceDBConfirmHost(dbURL, confirmHost string) error {
	parsed, err := url.Parse(dbURL)
	if err != nil {
		return fmt.Errorf("invalid database URL: %w", err)
	}
	host := parsed.Hostname()
	if host == "" {
		return errors.New("database URL missing hostname")
	}
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return nil
	}
	if confirmHost == "" {
		return fmt.Errorf("refusing migration on non-local host %q: set DB_CONFIRM_HOST=%s", host, host)
	}
	if confirmHost != host {
		return fmt.Errorf("DB_CONFIRM_HOST %q does not match target host %q", confirmHost, host)
	}
	return nil
}

func decode32ByteHex(envKey string) ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv(envKey))
	if raw == "" {
		return nil, fmt.Errorf("%s is required (64 hex characters)", envKey)
	}
	b, err := hex.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%s must be valid hex: %w", envKey, err)
	}
	if len(b) != 32 {
		return nil, fmt.Errorf("%s must decode to exactly 32 bytes, got %d", envKey, len(b))
	}
	return b, nil
}

func envOr(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

func durationOr(k string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(k))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s duration %q: %w", k, raw, err)
	}
	return d, nil
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
