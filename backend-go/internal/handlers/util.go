package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"net/mail"
	"strconv"
	"strings"
)

func validEmail(s string) bool {
	if s == "" || strings.ContainsAny(s, " <>") {
		return false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s {
		return false
	}
	at := strings.LastIndex(s, "@")
	return at > 0 && strings.Contains(s[at+1:], ".")
}

// defaultPassword is the last 6 characters of the Thai ID / passport, else "admin123" (TS rule).
func defaultPassword(src string) string {
	r := []rune(src)
	if len(r) >= 6 {
		return string(r[len(r)-6:])
	}
	return "admin123"
}

func normalizePrefix(s string) *string {
	v := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), ".", "")
	var out string
	switch v {
	case "mr":
		out = "Mr."
	case "ms":
		out = "Ms."
	case "mrs":
		out = "Mrs."
	default:
		return nil
	}
	return &out
}

func normalizeGender(s string) *string {
	var out string
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "male", "m":
		out = "Male"
	case "female", "f":
		out = "Female"
	default:
		return nil
	}
	return &out
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func randomEmployeeID() string { return fmt.Sprintf("EMP-%d", 1000+rand.IntN(9000)) }

// jsonNumber reads a JSON number or numeric string (zod z.union([z.string(), z.number()])).
func jsonNumber(raw json.RawMessage) (float64, bool) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return 0, false
	}
	var f float64
	if json.Unmarshal(raw, &f) != nil {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return 0, false
		}
		var err error
		if f, err = strconv.ParseFloat(strings.TrimSpace(s), 64); err != nil {
			return 0, false
		}
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// parseSalary mirrors `salary ? parseFloat(salary) : null`: absent, "", 0 or invalid → nil.
func parseSalary(raw json.RawMessage) *float64 {
	f, ok := jsonNumber(raw)
	if !ok || f == 0 {
		return nil
	}
	return &f
}

func parseSalaryString(s string) *float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f == 0 || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

// rowStr reads a bulk-import cell that may be a JSON string or number.
func rowStr(row map[string]json.RawMessage, key string) string {
	raw, ok := row[key]
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return ""
}
