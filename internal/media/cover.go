package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // Register cover decoders for image.Decode.
	_ "image/png"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func RepairImage(b []byte) (img []byte, w, h int, ext string, err error) {
	for i := range min(1024, len(b)) {
		if !bytes.HasPrefix(b[i:], []byte("\xff\xd8\xff")) && !bytes.HasPrefix(b[i:], []byte("\x89PNG\r\n\x1a\n")) {
			continue
		}
		picture, format, err := image.Decode(bytes.NewReader(b[i:]))
		if err == nil {
			if format == "jpeg" {
				format = "jpg"
			}
			return b[i:], picture.Bounds().Dx(), picture.Bounds().Dy(), "." + format, nil
		}
	}
	return nil, 0, 0, "", errors.New("invalid cover image")
}

// Picture copies one picture stream, using the index found by Probe.
func (t Tools) Picture(ctx context.Context, audio string, stream int) ([]byte, error) {
	program := t.FFmpeg
	if program == "" {
		program = "ffmpeg"
	}
	return run(ctx, program, "-v", "error", "-i", audio, "-map", fmt.Sprintf("0:%d", stream), "-frames:v", "1", "-c", "copy", "-f", "image2pipe", "pipe:1")
}
func (t Tools) ExtractCover(ctx context.Context, audio, dest string) (book.Cover, bool, error) {
	info, err := t.Probe(ctx, audio)
	if err != nil || !info.HasPicture {
		return book.Cover{}, false, err
	}
	data, err := t.Picture(ctx, audio, info.Picture)
	if err != nil {
		return book.Cover{}, false, err
	}
	img, w, h, _, err := RepairImage(data)
	if err != nil {
		return book.Cover{}, false, err
	}
	if err = book.WriteFile(dest, img); err != nil {
		return book.Cover{}, false, err
	}
	return book.Cover{File: dest, From: audio, Width: w, Height: h}, true, nil
}
