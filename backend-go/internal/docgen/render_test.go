package docgen

import (
	"bytes"
	"reflect"
	"testing"
)

func charWidth(s string) float64 { return float64(len(s)) }

func TestWrap(t *testing.T) {
	cases := []struct {
		text string
		max  float64
		want []string
	}{
		{"aaa bbb ccc", 7, []string{"aaa bbb", "ccc"}},
		{"abcdefghij k", 5, []string{"abcdefghij", "k"}}, // long word stays on its own line
		{"one", 100, []string{"one"}},
		{"a  b", 10, []string{"a  b"}}, // split on single spaces, like the TS split(" ")
	}
	for _, c := range cases {
		if got := Wrap(c.text, c.max, charWidth); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Wrap(%q, %v) = %q, want %q", c.text, c.max, got, c.want)
		}
	}
}

func TestRenderProducesPDF(t *testing.T) {
	pdf, err := Render(SalaryCert(NewSalaryData(emp, sc, nil, now)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("not a PDF: %q", pdf[:min(len(pdf), 16)])
	}
	if !bytes.Contains(pdf, []byte("/Count 1")) {
		t.Error("want exactly one page")
	}
}

func TestRenderThaiText(t *testing.T) {
	if _, err := Render([]Para{{Text: "สมชาย ใจดี"}, blank, {Text: "Title", Size: 15, Center: true}}); err != nil {
		t.Fatal(err)
	}
}
