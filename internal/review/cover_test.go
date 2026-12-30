package review

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func TestGenerateCover(t *testing.T) {
	d := service.Detail{Book: book.Book{Status: book.NeedsApproval, Stage: book.Match}, Document: &book.Document{
		Details: &book.Details{Title: "The Scout Mindset", Credits: []book.Credit{{Role: "author", Name: "Julia Galef"}}},
	}}
	a := Answer{Action: "generate"}
	first, err := a.GeneratedCover(d)
	if err != nil {
		t.Fatal(err)
	}
	again, err := a.GeneratedCover(d)
	if err != nil || !bytes.Equal(first, again) {
		t.Fatal("cover changed on retry", err)
	}
	a.Value = "1"
	data, err := a.GeneratedCover(d)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != 1000 || img.Bounds().Dy() != 1000 {
		t.Fatal("invalid dimensions", err)
	}
	if img.At(0, 0) == img.At(500, 694) || bytes.Equal(data, first) {
		t.Fatal("blank cover")
	}
	a.Value = "13"
	if _, err := a.GeneratedCover(d); err == nil {
		t.Fatal("invalid palette accepted")
	}
	d.Document.Details.Title = strings.Repeat("Long title ", 12)
	a.Value = "2"
	if _, err := a.GeneratedCover(d); err != nil {
		t.Fatal(err)
	}
	d.Document.Details.Cover = &book.Cover{File: "cover.jpg"}
	if Ask(d, false).Offers("generate") {
		t.Fatal("generated artwork should be a last resort")
	}
}
