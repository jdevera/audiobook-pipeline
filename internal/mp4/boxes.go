package mp4

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

type Box struct {
	Type         string
	Offset, Size int64
	File         io.ReaderAt
}

func Open(path string) (Box, *os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return Box{}, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return Box{}, nil, errors.Join(err, f.Close())
	}
	return Box{File: f, Size: info.Size()}, f, nil
}

func (b Box) Data() ([]byte, error) {
	if b.Size > 64<<20 {
		return nil, fmt.Errorf("%s box too large", b.Type)
	}
	data := make([]byte, b.Size)
	_, err := b.File.ReadAt(data, b.Offset)
	return data, err
}

func (b Box) Each(ctx context.Context, skip int64, visit func(Box) error) error {
	if skip > b.Size {
		return io.ErrUnexpectedEOF
	}
	for pos := skip; pos < b.Size; {
		if err := ctx.Err(); err != nil {
			return err
		}
		var h [16]byte
		if b.Size-pos < 8 {
			return io.ErrUnexpectedEOF
		}
		if _, err := b.File.ReadAt(h[:8], b.Offset+pos); err != nil {
			return err
		}
		n := int64(binary.BigEndian.Uint32(h[:4]))
		header := int64(8)
		switch n {
		case 0:
			n = b.Size - pos
		case 1:
			if b.Size-pos < 16 {
				return io.ErrUnexpectedEOF
			}
			if _, err := b.File.ReadAt(h[8:], b.Offset+pos+8); err != nil {
				return err
			}
			n = int64(binary.BigEndian.Uint64(h[8:])) // #nosec G115 -- Negative lengths fail the bounds check below.
			header = 16
		}
		if n < header || n > b.Size-pos {
			return fmt.Errorf("invalid %q box length", h[4:8])
		}
		child := Box{string(h[4:8]), b.Offset + pos + header, n - header, b.File}
		if err := visit(child); err != nil {
			return err
		}
		pos += n
	}
	return nil
}

func (b Box) Walk(ctx context.Context, path []string, visit func(Box) error) error {
	if len(path) == 0 {
		return visit(b)
	}
	var skip int64
	if b.Type == "meta" {
		skip = 4
	}
	return b.Each(ctx, skip, func(child Box) error {
		if child.Type != path[0] {
			return nil
		}
		return child.Walk(ctx, path[1:], visit)
	})
}
