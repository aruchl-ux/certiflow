package format

import (
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	cases := map[string]string{
		"2026-05-13":               "2026-05-13T00:00:00Z",
		"2026-05-13T10:20:30.123Z": "2026-05-13T10:20:30.123Z",
		"2026-05-13T10:20:30":      "2026-05-13T10:20:30Z",
		"2026-05-13T10:20":         "2026-05-13T10:20:00Z",
		"2026/05/13":               "2026-05-13T00:00:00Z",
		"5/13/2026":                "2026-05-13T00:00:00Z",
		"05/13/2026":               "2026-05-13T00:00:00Z",
		" 2026-05-13 ":             "2026-05-13T00:00:00Z",
	}
	for in, want := range cases {
		got := ParseDate(in)
		if got == nil {
			t.Errorf("ParseDate(%q) = nil", in)
			continue
		}
		if s := got.Format(time.RFC3339Nano); s != want {
			t.Errorf("ParseDate(%q) = %s, want %s", in, s, want)
		}
	}
	for _, bad := range []string{"", "   ", "not a date", "2026-13-40"} {
		if got := ParseDate(bad); got != nil {
			t.Errorf("ParseDate(%q) = %v, want nil", bad, got)
		}
	}
}

func TestLongDate(t *testing.T) {
	d := time.Date(2026, 1, 5, 23, 0, 0, 0, time.UTC)
	if got := LongDate(&d); got != "January 05, 2026" {
		t.Errorf("LongDate = %q", got)
	}
	if got := LongDate(nil); got != "" {
		t.Errorf("LongDate(nil) = %q", got)
	}
}

func TestMoney(t *testing.T) {
	cases := map[float64]string{
		0: "0.00", 5: "5.00", 1234.5: "1,234.50", 1234567.891: "1,234,567.89", 999: "999.00", 1000: "1,000.00", -1500: "-1,500.00",
	}
	for in, want := range cases {
		if got := Money(in); got != want {
			t.Errorf("Money(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestNumber(t *testing.T) {
	cases := map[float64]string{
		50000: "50,000", 1234.5: "1,234.5", 1234.5678: "1,234.568", 12: "12", 0.25: "0.25",
	}
	for in, want := range cases {
		if got := Number(in); got != want {
			t.Errorf("Number(%v) = %q, want %q", in, got, want)
		}
	}
}
