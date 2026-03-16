// Package infrastructure provides factory functions for external service connections.
//
// SINGLE RESPONSIBILITY PRINCIPLE:
// Config loading is separated from business logic. This file defines
// strongly-typed config structs and a single LoadConfig() function.
// No other package calls Viper directly — they all receive typed config.
//
// DEPENDENCY INVERSION PRINCIPLE:
// Other packages depend on these config STRUCTS (plain data), not on Viper.
// If we switch from Viper to env-only config, only this file changes.

package infrastructure

import (
	"strings"
	"time"

	"github.com/spf13/viper"
)

// ------------------------------------------------------------------
// AppConfig is the root config struct — mirrors config.yaml exactly
// ------------------------------------------------------------------
// Every field maps to a YAML key. Sub-structs group related settings.
// Using structs instead of raw viper.Get() calls gives us:
//   1. Type safety — compiler catches typos
//   2. Documentation — struct tags describe each field
//   3. Testability — you can create configs in code without YAML files

type AppConfig struct {
	Server    ServerConfig              `mapstructure:"server"`
	Redis     RedisConfig               `mapstructure:"redis"`
	Postgres  PostgresConfig            `mapstructure:"postgres"`
	Cache     CacheConfig               `mapstructure:"cache"`
	APIKeys   map[string]APIKeyConfig   `mapstructure:"api_keys"`
	Providers []ProviderConfig          `mapstructure:"providers"`
	Pricing   map[string]PricingConfig  `mapstructure:"pricing"`
}

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Port int `mapstructure:"port"` // Listen port (e.g., 8080)
}

// RedisConfig holds Redis connection settings.
type RedisConfig struct {
	Addr     string `mapstructure:"addr"`     // e.g., "localhost:6379"
	Password string `mapstructure:"password"` // empty if no auth
	DB       int    `mapstructure:"db"`       // database number 0-15
}

// PostgresConfig holds PostgreSQL connection settings.
type PostgresConfig struct {
	DSN string `mapstructure:"dsn"` // connection string
}

// CacheConfig holds cache behavior settings.
type CacheConfig struct {
	TTL string `mapstructure:"ttl"` // e.g., "1h", "30m"
}

// APIKeyConfig defines a single API key's permissions.
type APIKeyConfig struct {
	Tier              string `mapstructure:"tier"`                // "free", "paid", "enterprise"
	RequestsPerMinute int    `mapstructure:"requests_per_minute"` // rate limit
}

// ProviderConfig defines an LLM provider's connection details.
type ProviderConfig struct {
	Name     string   `mapstructure:"name"`
	Type     string   `mapstructure:"type"`     // "groq", "gemini", "ollama"
	BaseURL  string   `mapstructure:"base_url"`
	APIKey   string   `mapstructure:"api_key"`
	Models   []string `mapstructure:"models"`
	Priority int      `mapstructure:"priority"` // lower = tried first
}

// PricingConfig holds per-model token pricing.
type PricingConfig struct {
	Input  float64 `mapstructure:"input"`  // USD per 1K input tokens
	Output float64 `mapstructure:"output"` // USD per 1K output tokens
}

// ------------------------------------------------------------------
// ParseCacheTTL converts the TTL string to a time.Duration
// ------------------------------------------------------------------

func (c *CacheConfig) ParseCacheTTL() time.Duration {
	d, err := time.ParseDuration(c.TTL)
	if err != nil {
		return 1 * time.Hour // sensible default
	}
	return d
}

// ------------------------------------------------------------------
// LoadConfig reads config.yaml and returns a typed AppConfig
// ------------------------------------------------------------------
// This is the ONLY place Viper is called. Every other package
// receives its config as a plain struct — no Viper dependency.

func LoadConfig() (*AppConfig, error) {
	v := viper.New()

	v.SetConfigName("config")
	v.SetConfigType("yaml")
	v.AddConfigPath("./config")
	v.AddConfigPath(".")

	// Allow environment variables to override config file values
	// e.g., SERVER_PORT=9090 overrides server.port
	v.AutomaticEnv()
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	if err := v.ReadInConfig(); err != nil {
		return nil, err
	}

	var cfg AppConfig
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}
