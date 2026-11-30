// Package format holds date parsing and the en-US text formatting the TS backend
// got from Date/Number.toLocaleString.
package format

import (
	"math"
	"strconv"
	"strings"
	"time"
)

var dateLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04",
	"2006-01-02",
	"2006/01/02",
	"1/2/2006", // also accepts 05/13/2026
}

// ParseDate accepts the formats the frontend and CSV import send. It returns nil for empty or invalid input.
func ParseDate(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

// LongDate matches toLocaleDateString("en-US", {year:"numeric", month:"long", day:"2-digit"}) in UTC.
func LongDate(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format("January 02, 2006")
}

// Money matches toLocaleString("en-US", {minimumFractionDigits: 2}) for 2-decimal values.
func Money(v float64) string {
	return group(strconv.FormatFloat(v, 'f', 2, 64))
}

// Number matches the default toLocaleString(): at most 3 fraction digits, trailing zeros trimmed.
func Number(v float64) string {
	return group(strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64))
}

func group(s string) string {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	intPart, frac, hasFrac := strings.Cut(s, ".")
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if hasFrac {
		out += "." + frac
	}
	if neg {
		out = "-" + out
	}
	return out
}
