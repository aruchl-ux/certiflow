package main

import (
	"reflect"
	"testing"
)

func TestNormalize(t *testing.T) {
	in := map[string]any{
		"id":         "3f1c2b8e-1d2a-4c3b-9e8f-0a1b2c3d4e5f",
		"created_at": "2026-11-30T09:00:00.123",
		"updated_at": "2026-11-30T09:00:00.123Z",
		"token":      "eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOiJ4In0.sig-_x",
		"file_url":   "https://x.supabase.co/storage/v1/object/sign/documents/a.pdf?token=abc",
		"request_id": "REQ-001",
		"list":       []any{"2026-01-01T00:00:00Z", 5.0},
	}
	want := map[string]any{
		"id": "<uuid>", "created_at": "<timestamp>", "updated_at": "<timestamp>", "token": "<jwt>",
		"file_url": "<signed-url>", "request_id": "REQ-001", "list": []any{"<timestamp>", 5.0},
	}
	if got := normalize(in); !reflect.DeepEqual(got, want) {
		t.Errorf("normalize = %#v", got)
	}
}
