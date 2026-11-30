// Command parity runs a fixed API scenario against a CertiFlow backend and records normalized
// responses, or compares two recordings. Run it against a freshly seeded database (prisma/seed.ts users).
//
// WARNING: the scenario creates and deletes data. Point the backends only at a disposable or staging
// database, never production. Between runs, reset with TRUNCATE and reseed.
//
//	go run ./scripts/parity -base http://localhost:8787 -out parity-ts.json
//	go run ./scripts/parity -base http://localhost:3001 -out parity-go.json
//	go run ./scripts/parity -compare parity-ts.json parity-go.json
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"strings"
	"time"
)

type Step struct {
	Name   string `json:"name"`
	Status int    `json:"status"`
	Body   any    `json:"body"`
}

func main() {
	base := flag.String("base", "", "backend base URL")
	out := flag.String("out", "", "file to write the recording to")
	compare := flag.Bool("compare", false, "compare two recordings given as arguments")
	flag.Parse()
	if *compare {
		if flag.NArg() != 2 {
			log.Fatal("usage: parity -compare a.json b.json")
		}
		os.Exit(compareFiles(flag.Arg(0), flag.Arg(1)))
	}
	if *base == "" || *out == "" {
		log.Fatal("usage: parity -base URL -out FILE")
	}
	steps := runScenario(strings.TrimRight(*base, "/"))
	b, _ := json.MarshalIndent(steps, "", "  ")
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("recorded %d steps to %s\n", len(steps), *out)
}

type client struct {
	base  string
	hc    *http.Client
	steps []Step
}

// call records the normalized response and returns the raw decoded body for id capture.
func (c *client) call(name, method, path, token string, body any) any {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rdr)
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var v any
	if json.Unmarshal(raw, &v) != nil {
		v = string(raw)
	}
	c.steps = append(c.steps, Step{Name: name, Status: resp.StatusCode, Body: normalize(v)})
	return v
}

func str(v any, key string) string {
	m, _ := v.(map[string]any)
	s, _ := m[key].(string)
	return s
}

// must aborts the run when a captured token or id is empty (misconfigured URL, unseeded database).
func must(name, v string) string {
	if v == "" {
		log.Fatalf("precondition failed: %s is empty (wrong -base URL or unseeded database?)", name)
	}
	return v
}

// employeeIDFor finds the Employee.id of email in a GET /api/admin/users response.
func employeeIDFor(users any, email string) string {
	list, _ := users.([]any)
	for _, u := range list {
		m, _ := u.(map[string]any)
		if m["email"] != email {
			continue
		}
		emp := m["Employee"]
		if arr, ok := emp.([]any); ok && len(arr) > 0 {
			emp = arr[0]
		}
		return must("Employee.id of "+email, str(emp, "id"))
	}
	log.Fatalf("no employee for %s", email)
	return ""
}

func runScenario(base string) []Step {
	c := &client{base: base, hc: &http.Client{Timeout: 60 * time.Second}}
	login := func(name, email string) string {
		return must("token for "+email, str(c.call(name, "POST", "/api/auth/login", "", map[string]string{"email": email, "password": "admin123"}), "token"))
	}

	c.call("login_bad_password", "POST", "/api/auth/login", "", map[string]string{"email": "super@certiflow.com", "password": "nope"})
	sup := login("login_super", "super@certiflow.com")
	adm := login("login_admin", "admin@certiflow.com")
	emp := login("login_employee", "somchai@certiflow.com")

	c.call("emp_list_empty", "GET", "/api/employee/requests", emp, nil)
	reqID := must("request id", str(c.call("emp_create_salary", "POST", "/api/employee/requests", emp,
		map[string]any{"doc_type": "salary_cert", "doc_lang": "EN", "reason": "financial"}), "id"))
	c.call("emp_create_salary_cooldown", "POST", "/api/employee/requests", emp,
		map[string]any{"doc_type": "salary_cert", "doc_lang": "EN", "reason": "financial"})
	c.call("emp_create_visa_missing", "POST", "/api/employee/requests", emp,
		map[string]any{"doc_type": "visa_letter", "doc_lang": "EN", "reason": "visa", "country_prefer_travel": "Japan"})
	c.call("emp_create_bad_type", "POST", "/api/employee/requests", emp,
		map[string]any{"doc_type": "nope", "doc_lang": "EN", "reason": "other"})
	time.Sleep(5 * time.Second) // let background generation finish

	c.call("admin_list_requests", "GET", "/api/admin/requests", adm, nil)
	c.call("admin_issue", "POST", "/api/admin/requests/"+reqID+"/issue", adm, nil)
	c.call("admin_issue_again", "POST", "/api/admin/requests/"+reqID+"/issue", adm, nil)
	c.call("admin_pickup", "POST", "/api/admin/requests/"+reqID+"/pickup", adm, nil)
	c.call("emp_download", "GET", "/api/employee/downloads/"+reqID, emp, nil)
	c.call("emp_on_admin_route", "GET", "/api/admin/users", emp, nil)

	newUser := must("new user id", str(c.call("admin_create_employee", "POST", "/api/admin/users", adm, map[string]any{
		"email": "parity.emp@certiflow.com", "role": "EMPLOYEE", "emp_id": "EMP-PARITY", "first_name": "Pari",
		"last_name": "Ty", "thai_id": "1234500000999", "salary": "30000",
	}), "userId"))
	c.call("admin_create_duplicate", "POST", "/api/admin/users", adm, map[string]any{"email": "parity.emp@certiflow.com", "role": "EMPLOYEE"})
	c.call("ga_create_admin_forbidden", "POST", "/api/admin/users", adm, map[string]any{"email": "x@certiflow.com", "role": "GENERAL_ADMIN"})
	c.call("super_create_super_forbidden", "POST", "/api/admin/users", sup, map[string]any{"email": "y@certiflow.com", "role": "SUPER_ADMIN"})
	c.call("admin_patch_user", "PATCH", "/api/admin/users/"+newUser, adm, map[string]any{"first_name": "Parity"})
	c.call("admin_reset_password", "POST", "/api/admin/users/"+newUser+"/reset-password", adm, nil)
	users := c.call("admin_list_employees", "GET", "/api/admin/users?role=EMPLOYEE", adm, nil)
	somchai := employeeIDFor(users, "somchai@certiflow.com")

	scID := must("service charge id", str(c.call("sc_create", "POST", "/api/admin/service-charges", adm,
		map[string]any{"employee_id": somchai, "month": 10, "year": 2026, "amount": "1500.50"}), "id"))
	c.call("sc_create_duplicate", "POST", "/api/admin/service-charges", adm,
		map[string]any{"employee_id": somchai, "month": 10, "year": 2026, "amount": 1})
	c.call("sc_patch", "PATCH", "/api/admin/service-charges/"+scID, adm, map[string]any{"amount": 2000})
	c.call("sc_list", "GET", "/api/admin/service-charges", adm, nil)
	c.call("sc_distribute", "POST", "/api/admin/service-charges/distribute", adm, map[string]any{"month": 11, "year": 2026, "total_pool": 1000})
	c.call("sc_delete", "DELETE", "/api/admin/service-charges/"+scID, adm, nil)

	c.call("bulk_import", "POST", "/api/admin/employees/bulk", adm, []map[string]any{
		{"email": "parity.bulk@certiflow.com", "thai_id": "5555566666777", "first_name": "Bulk"},
		{"email": ""},
	})
	c.call("admin_delete_request", "DELETE", "/api/admin/requests/"+reqID, adm, nil)
	c.call("admin_delete_user", "DELETE", "/api/admin/users/"+newUser, adm, nil)
	c.call("change_password_short", "POST", "/api/auth/change-password", emp, map[string]string{"currentPassword": "admin123", "newPassword": "123"})
	c.call("logout", "POST", "/api/auth/logout", "", nil)
	return c.steps
}

var (
	uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	tsRe   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:?\d{2})?$`)
	jwtRe  = regexp.MustCompile(`^eyJ[\w-]*\.[\w-]*\.[\w-]*$`)
)

// normalize masks values that legitimately differ between runs.
func normalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalize(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = normalize(x[i])
		}
		return out
	case string:
		switch {
		case uuidRe.MatchString(x):
			return "<uuid>"
		case tsRe.MatchString(x):
			return "<timestamp>"
		case jwtRe.MatchString(x):
			return "<jwt>"
		case strings.Contains(x, "token="):
			return "<signed-url>"
		}
	}
	return v
}

func load(path string) []Step {
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	var s []Step
	if err := json.Unmarshal(b, &s); err != nil {
		log.Fatalf("%s: %v", path, err)
	}
	return s
}

func compareFiles(a, b string) int {
	sa, sb := load(a), load(b)
	if len(sa) == 0 || len(sb) == 0 {
		fmt.Printf("error: empty recording (%s: %d steps, %s: %d steps)\n", a, len(sa), b, len(sb))
		return 1
	}
	n := max(len(sa), len(sb))
	diffs := 0
	for i := 0; i < n; i++ {
		if i >= len(sa) || i >= len(sb) {
			fmt.Printf("step %d present in only one recording\n", i)
			diffs++
			continue
		}
		x, y := sa[i], sb[i]
		if x.Name == y.Name && x.Status == y.Status && reflect.DeepEqual(x.Body, y.Body) {
			continue
		}
		diffs++
		bx, _ := json.Marshal(x.Body)
		by, _ := json.Marshal(y.Body)
		fmt.Printf("--- %s\n  A %d %s\n  B %d %s\n", x.Name, x.Status, bx, y.Status, by)
	}
	fmt.Printf("%d of %d steps differ\n", diffs, n)
	if diffs > 0 {
		return 1
	}
	return 0
}
