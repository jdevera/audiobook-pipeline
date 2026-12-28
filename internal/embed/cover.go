package embed

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func jpegBytes(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	return buf.Bytes(), err
}

func cover(src, dir string) ([]byte, int, error) {
	raw, err := os.ReadFile(src)
	if err != nil {
		return nil, 0, err
	}
	img, kind, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, err
	}
	if kind != "jpeg" {
		raw, err = jpegBytes(img)
		if err != nil {
			return nil, 0, err
		}
	}
	if err = book.WriteFile(filepath.Join(dir, "cover.jpg"), raw); err != nil {
		return nil, 0, err
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	size := max(w, h)
	if size <= 1000 {
		return raw, size, nil
	}
	width, height := max(1, w*1000/size), max(1, h*1000/size)
	small := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			var r, g, b, n uint64
			for sy := y * h / height; sy < (y+1)*h/height; sy++ {
				for sx := x * w / width; sx < (x+1)*w/width; sx++ {
					red, green, blue, _ := img.At(bounds.Min.X+sx, bounds.Min.Y+sy).RGBA()
					r += uint64(red)
					g += uint64(green)
					b += uint64(blue)
					n++
				}
			}
			small.SetRGBA(x, y, color.RGBA{channel(r, n), channel(g, n), channel(b, n), 255})
		}
	}
	data, err := jpegBytes(small)
	return data, 1000, err
}

func channel(total, count uint64) uint8 {
	return uint8(min(255, total/count>>8))
}
