package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func required() map[string]string {
	return map[string]string{
		"DATABASE_URL":              "postgres://x",
		"SUPABASE_URL":              "https://p.supabase.co/",
		"SUPABASE_SERVICE_ROLE_KEY": "k",
		"JWT_SECRET":                "s",
	}
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(required()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != "3001" {
		t.Errorf("Port = %q, want 3001", c.Port)
	}
	if c.SupabaseURL != "https://p.supabase.co" {
		t.Errorf("SupabaseURL = %q, want trailing slash trimmed", c.SupabaseURL)
	}
	if len(c.FrontendOrigins) != 1 || c.FrontendOrigins[0] != "http://localhost:5173" {
		t.Errorf("FrontendOrigins = %v", c.FrontendOrigins)
	}
	if c.DocgenConcurrency != 4 {
		t.Errorf("DocgenConcurrency = %d, want 4", c.DocgenConcurrency)
	}
	if c.IsProduction() || c.IsDevelopment() {
		t.Error("empty NODE_ENV must be neither production nor development")
	}
}

func TestLoadMissingRequired(t *testing.T) {
	m := required()
	delete(m, "JWT_SECRET")
	delete(m, "DATABASE_URL")
	_, err := Load(env(m))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL, JWT_SECRET") {
		t.Fatalf("err = %v, want both names sorted", err)
	}
}

func TestLoadOverrides(t *testing.T) {
	m := required()
	m["FRONTEND_URL"] = " https://a.dev , ,https://b.dev"
	m["PORT"] = "8080"
	m["NODE_ENV"] = "production"
	m["DOCGEN_CONCURRENCY"] = "2"
	c, err := Load(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.FrontendOrigins, "|") != "https://a.dev|https://b.dev" {
		t.Errorf("FrontendOrigins = %v", c.FrontendOrigins)
	}
	if c.Port != "8080" || !c.IsProduction() || c.DocgenConcurrency != 2 {
		t.Errorf("overrides not applied: %+v", c)
	}
}

func TestLoadBadConcurrency(t *testing.T) {
	m := required()
	m["DOCGEN_CONCURRENCY"] = "0"
	if _, err := Load(env(m)); err == nil {
		t.Fatal("want error for DOCGEN_CONCURRENCY=0")
	}
}
