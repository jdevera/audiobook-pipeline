package match

import (
	"fmt"
	"image"
	"os"
	"path/filepath"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func HasBanner(img image.Image) bool {
	bounds := img.Bounds()
	if bounds.Empty() {
		return false
	}
	var yellow, total [10]int
	for y := range 140 {
		for x := range 140 {
			band := (x + y) / 28
			r, g, b, _ := img.At(bounds.Min.X+(360+x)*bounds.Dx()/500, bounds.Min.Y+(360+y)*bounds.Dy()/500).RGBA()
			total[band]++
			if r > 200*257 && g > 170*257 && b < 90*257 {
				yellow[band]++
			}
		}
	}
	var middle float64
	for i, n := range total {
		share := float64(yellow[i]) / float64(n)
		if (i < 2 || i >= 7) && share >= .15 {
			return false
		}
		if i >= 3 && i <= 6 {
			middle += share
		}
	}
	return middle/4 >= .5
}
func inspect(dir string, cover book.Cover) (book.Cover, []string, error) {
	if !filepath.IsLocal(cover.File) {
		return cover, nil, fmt.Errorf("invalid cover path: %s", cover.File)
	}
	f, err := os.Open(filepath.Join(dir, cover.File))
	if err != nil {
		return cover, nil, err
	}
	img, _, err := image.Decode(f)
	closeErr := f.Close()
	if err != nil {
		return cover, nil, err
	}
	if closeErr != nil {
		return cover, nil, closeErr
	}
	cover.Width = img.Bounds().Dx()
	cover.Height = img.Bounds().Dy()
	var doubts []string
	if HasBanner(img) {
		doubts = append(doubts, "the cover has Audible's banner")
	}
	if min(cover.Width, cover.Height) < 1000 {
		doubts = append(doubts, "the cover is under 1000 px")
	}
	if cover.Width != cover.Height {
		doubts = append(doubts, "the cover is not square")
	}
	return cover, doubts, nil
}

type inspectedCover struct {
	cover  book.Cover
	issues []string
}

func chooseCover(dir string, candidates []book.Cover, checked map[string]inspectedCover) (*book.Cover, []string, error) {
	var best *book.Cover
	doubts := []string{"no cover"}
	for _, candidate := range candidates {
		saved, ok := checked[candidate.File]
		if !ok {
			cover, issues, err := inspect(dir, candidate)
			if err != nil {
				return nil, nil, err
			}
			saved = inspectedCover{cover, issues}
			checked[candidate.File] = saved
		}
		cover, issues := saved.cover, saved.issues
		if len(issues) == 0 {
			return &cover, nil, nil
		}
		if best == nil || cover.Width*cover.Height > best.Width*best.Height {
			best = &cover
			doubts = issues
		}
	}
	return best, doubts, nil
}
