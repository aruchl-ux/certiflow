package storage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type call struct {
	Method, Path, Auth, APIKey, Upsert, ContentType string
	Body                                            []byte
	EscapedPath                                     string
}

func server(t *testing.T, status int, resp string) (*httptest.Server, *[]call) {
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, call{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("apikey"),
			r.Header.Get("x-upsert"), r.Header.Get("Content-Type"), b, r.URL.EscapedPath()})
		w.WriteHeader(status)
		io.WriteString(w, resp)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

var ctx = context.Background()

func TestUpload(t *testing.T) {
	srv, calls := server(t, 200, `{"Key":"documents/a.pdf"}`)
	c := New(srv.URL+"/", "svc-key", nil)
	if err := c.Upload(ctx, "documents", "a.pdf", "application/pdf", []byte("%PDF")); err != nil {
		t.Fatal(err)
	}
	got := (*calls)[0]
	if got.Method != "POST" || got.Path != "/storage/v1/object/documents/a.pdf" || got.Upsert != "true" ||
		got.Auth != "Bearer svc-key" || got.APIKey != "svc-key" || got.ContentType != "application/pdf" || string(got.Body) != "%PDF" {
		t.Errorf("call = %+v", got)
	}
}

func TestNestedNameEscapedPerSegment(t *testing.T) {
	srv, calls := server(t, 200, `{"Key":"documents/certs/my file.pdf"}`)
	c := New(srv.URL, "k", nil)
	if err := c.Upload(ctx, "documents", "certs/my file.pdf", "application/pdf", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if got, want := (*calls)[0].EscapedPath, "/storage/v1/object/documents/certs/my%20file.pdf"; got != want {
		t.Errorf("upload escaped path = %q, want %q", got, want)
	}
	srv2, calls2 := server(t, 200, `{"signedURL":"/object/sign/documents/certs/my%20file.pdf?token=abc"}`)
	c2 := New(srv2.URL, "k", nil)
	if _, err := c2.SignedURL(ctx, "documents", "certs/my file.pdf", 60); err != nil {
		t.Fatal(err)
	}
	if got, want := (*calls2)[0].EscapedPath, "/storage/v1/object/sign/documents/certs/my%20file.pdf"; got != want {
		t.Errorf("sign escaped path = %q, want %q", got, want)
	}
}

func TestSignedURLBadResponseOmitsBody(t *testing.T) {
	const secret = "tok-SECRET-123"
	srv, _ := server(t, 200, `{"oops":"`+secret+`"}`)
	c := New(srv.URL, "k", nil)
	_, err := c.SignedURL(ctx, "documents", "a.pdf", 60)
	if err == nil {
		t.Fatal("want error for bad sign response")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error leaks response body: %v", err)
	}
}

func TestSignedURL(t *testing.T) {
	srv, calls := server(t, 200, `{"signedURL":"/object/sign/documents/a.pdf?token=abc"}`)
	c := New(srv.URL, "k", nil)
	url, err := c.SignedURL(ctx, "documents", "a.pdf", 259200)
	if err != nil {
		t.Fatal(err)
	}
	if want := srv.URL + "/storage/v1/object/sign/documents/a.pdf?token=abc"; url != want {
		t.Errorf("url = %q, want %q", url, want)
	}
	var body map[string]int
	json.Unmarshal((*calls)[0].Body, &body)
	if (*calls)[0].Path != "/storage/v1/object/sign/documents/a.pdf" || body["expiresIn"] != 259200 {
		t.Errorf("call = %+v body=%v", (*calls)[0], body)
	}
}

func TestEnsureBucketAlreadyExists(t *testing.T) {
	srv, calls := server(t, 400, `{"statusCode":"409","error":"Duplicate","message":"The resource already exists"}`)
	c := New(srv.URL, "k", nil)
	if err := c.EnsureBucket(ctx, "documents"); err != nil {
		t.Fatalf("already exists should be nil, got %v", err)
	}
	var body map[string]any
	json.Unmarshal((*calls)[0].Body, &body)
	if (*calls)[0].Path != "/storage/v1/bucket" || body["id"] != "documents" || body["public"] != false {
		t.Errorf("call = %+v", (*calls)[0])
	}
}

func TestErrorStatus(t *testing.T) {
	srv, _ := server(t, 500, `boom`)
	c := New(srv.URL, "k", nil)
	err := c.Upload(ctx, "documents", "a.pdf", "application/pdf", nil)
	se, ok := err.(*Error)
	if !ok || se.Status != 500 || se.Body != "boom" {
		t.Fatalf("err = %#v", err)
	}
}

func TestRemove(t *testing.T) {
	srv, calls := server(t, 200, `[]`)
	c := New(srv.URL, "k", nil)
	if err := c.Remove(ctx, "documents", "a.pdf"); err != nil {
		t.Fatal(err)
	}
	var body map[string][]string
	json.Unmarshal((*calls)[0].Body, &body)
	if (*calls)[0].Method != "DELETE" || (*calls)[0].Path != "/storage/v1/object/documents" || body["prefixes"][0] != "a.pdf" {
		t.Errorf("call = %+v", (*calls)[0])
	}
}
