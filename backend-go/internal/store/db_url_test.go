package store

import "testing"

func TestCleanURL(t *testing.T) {
	cases := map[string]string{
		"postgresql://u:p@h:6543/postgres?pgbouncer=true&connection_limit=1&sslmode=require": "postgresql://u:p@h:6543/postgres?sslmode=require",
		"postgres://u:p@h:5432/db":               "postgres://u:p@h:5432/db",
		"host=h user=u dbname=db pgbouncer=true": "host=h user=u dbname=db pgbouncer=true",
	}
	for in, want := range cases {
		if got := cleanURL(in); got != want {
			t.Errorf("cleanURL(%q) = %q, want %q", in, got, want)
		}
	}
}
