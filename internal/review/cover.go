package review

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strconv"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/jdevera/audiobook-pipeline/internal/service"
)

type palette struct {
	name            string
	background, ink uint32
}

var palettes = []palette{
	{"Navy", 0x102e45, 0xf6d8a4}, {"Burgundy", 0x822e41, 0xffefd7},
	{"Gold", 0xefd264, 0x263344}, {"Forest", 0x1c5547, 0xe6f0ca},
	{"Peach", 0xf5c6b7, 0x56223a}, {"Indigo", 0x3943a6, 0xfff5dc},
	{"Ivory", 0xece7da, 0x272c2f}, {"Rust", 0xa8421a, 0xfff0ce},
	{"Sky", 0xc3deed, 0x15344a}, {"Plum", 0x4c285c, 0xf1d6fa},
	{"Lime", 0xcee39e, 0x183f32}, {"Charcoal", 0x27272c, 0xf6d576},
}

func swatch(rgb uint32) *image.Uniform {
	return image.NewUniform(color.RGBA{R: byte(rgb >> 16 & 255), G: byte(rgb >> 8 & 255), B: byte(rgb & 255), A: 255})
}

func (a Answer) GeneratedCover(d service.Detail) ([]byte, error) {
	if a.Action != "generate" || !Ask(d, false).Offers(a.Action) {
		return nil, errors.New("this book does not need a generated cover")
	}
	v := d.Document.Details
	title := strings.Join(strings.Fields(v.Title), " ")
	author := names(v.Credits, "author")
	if title == "" || author == "" {
		return nil, errors.New("add a title and author first")
	}
	hash := sha256.Sum256([]byte(title + "\x00" + author))
	index := int(hash[0]) % len(palettes)
	if a.Value != "" {
		n, err := strconv.Atoi(a.Value)
		if err != nil || n < 1 || n > len(palettes) {
			return nil, errors.New("choose a color from 1 to 12")
		}
		index = n - 1
	}
	p := palettes[index]
	img := image.NewRGBA(image.Rect(0, 0, 1000, 1000))
	draw.Draw(img, img.Bounds(), swatch(p.background), image.Point{}, draw.Src)
	ink := swatch(p.ink)
	if err := lettering(img, ink, goregular.TTF, title, 170, 115, 635); err != nil {
		return nil, err
	}
	draw.Draw(img, image.Rect(430, 690, 570, 698), ink, image.Point{}, draw.Src)
	if err := lettering(img, ink, gobold.TTF, strings.ToUpper(author), 58, 735, 880); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func lettering(img *image.RGBA, ink *image.Uniform, data []byte, value string, size, top, bottom int) error {
	face, err := opentype.Parse(data)
	if err != nil {
		return err
	}
	for ; size >= 18; size -= 2 {
		f, err := opentype.NewFace(face, &opentype.FaceOptions{Size: float64(size), DPI: 72})
		if err != nil {
			return err
		}
		d := font.Drawer{Dst: img, Src: ink, Face: f}
		for _, r := range value {
			if _, ok := f.GlyphAdvance(r); !ok {
				_ = f.Close()
				return errors.New("the cover font cannot display this title or author. Choose an image instead")
			}
		}
		lines := wrap(&d, value)
		height := f.Metrics().Height.Ceil()
		if height*len(lines) > bottom-top {
			_ = f.Close()
			continue
		}
		y := top + (bottom-top-height*len(lines))/2 + f.Metrics().Ascent.Ceil()
		for _, line := range lines {
			d.Dot = fixed.P(500-d.MeasureString(line).Round()/2, y)
			d.DrawString(line)
			y += height
		}
		return f.Close()
	}
	return errors.New("text is too long for the cover")
}

func wrap(d *font.Drawer, value string) []string {
	var lines []string
	var line string
	for _, word := range strings.Fields(value) {
		if line != "" && d.MeasureString(line+" "+word).Ceil() > 840 {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		for _, r := range word {
			if d.MeasureString(line+string(r)).Ceil() > 840 {
				lines = append(lines, line)
				line = ""
			}
			line += string(r)
		}
	}
	return append(lines, line)
}
