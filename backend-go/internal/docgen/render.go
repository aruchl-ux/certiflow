package docgen

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"
)

// Layout constants from the TS buildPDF.
const (
	pageW       = 595.28
	pageH       = 841.89
	margin      = 72.0
	bodySize    = 11.0
	lineSpacing = 1.55
	fontFamily  = "Sarabun"
)

//go:embed fonts/Sarabun-Regular.ttf
var sarabun []byte

// Render draws paragraphs on one A4 page and returns the PDF bytes.
// Coordinates follow pdf-lib (y measured up from the bottom) and are converted for fpdf (y from the top).
func Render(paras []Para) ([]byte, error) {
	pdf := fpdf.NewCustom(&fpdf.InitType{UnitStr: "pt", Size: fpdf.SizeType{Wd: pageW, Ht: pageH}})
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.AddUTF8FontFromBytes(fontFamily, "", sarabun)
	pdf.AddPage()

	maxW := pageW - 2*margin
	y := pageH - margin
	for _, p := range paras {
		if p.Blank {
			y -= bodySize * 1.4
			continue
		}
		size := p.Size
		if size == 0 {
			size = bodySize
		}
		pdf.SetFont(fontFamily, "", size)
		for _, line := range Wrap(p.Text, maxW, pdf.GetStringWidth) {
			x := margin
			if p.Center {
				x = (pageW - pdf.GetStringWidth(line)) / 2
			}
			pdf.Text(x, pageH-y, line)
			y -= size * lineSpacing
		}
		y -= size * 0.9
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("render pdf: %w", err)
	}
	return buf.Bytes(), nil
}

// Wrap is the TS greedy word wrap: split on single spaces, break when the next word would overflow.
func Wrap(text string, maxWidth float64, width func(string) float64) []string {
	var lines []string
	line := ""
	for _, word := range strings.Split(text, " ") {
		test := word
		if line != "" {
			test = line + " " + word
		}
		if line != "" && width(test) > maxWidth {
			lines = append(lines, line)
			line = word
		} else {
			line = test
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}
