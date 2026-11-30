// Package config loads server configuration from environment variables.
package config

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type Config struct {
	DatabaseURL            string
	SupabaseURL            string
	SupabaseServiceRoleKey string
	JWTSecret              string
	FrontendOrigins        []string
	Env                    string // value of NODE_ENV, kept for parity with existing env files
	Port                   string
	DocgenConcurrency      int
}

func (c Config) IsProduction() bool  { return c.Env == "production" }
func (c Config) IsDevelopment() bool { return c.Env == "development" }

// Load reads configuration using getenv (os.Getenv in production).
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		DatabaseURL:            getenv("DATABASE_URL"),
		SupabaseURL:            strings.TrimRight(getenv("SUPABASE_URL"), "/"),
		SupabaseServiceRoleKey: getenv("SUPABASE_SERVICE_ROLE_KEY"),
		JWTSecret:              getenv("JWT_SECRET"),
		Env:                    getenv("NODE_ENV"),
		Port:                   getenv("PORT"),
		DocgenConcurrency:      4,
	}

	var missing []string
	for name, v := range map[string]string{
		"DATABASE_URL":              c.DatabaseURL,
		"SUPABASE_URL":              c.SupabaseURL,
		"SUPABASE_SERVICE_ROLE_KEY": c.SupabaseServiceRoleKey,
		"JWT_SECRET":                c.JWTSecret,
	} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return Config{}, fmt.Errorf("missing required env: %s", strings.Join(missing, ", "))
	}

	if c.Port == "" {
		c.Port = "3001"
	}

	origins := getenv("FRONTEND_URL")
	if origins == "" {
		origins = "http://localhost:5173"
	}
	for _, o := range strings.Split(origins, ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.FrontendOrigins = append(c.FrontendOrigins, o)
		}
	}

	if v := getenv("DOCGEN_CONCURRENCY"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("DOCGEN_CONCURRENCY must be a positive integer, got %q", v)
		}
		c.DocgenConcurrency = n
	}
	return c, nil
}
