package tags

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/mp4"
)

func decode(key string, data []byte) (string, error) {
	switch key {
	case "trkn", "disk":
		if len(data) < 6 {
			return "", io.ErrUnexpectedEOF
		}
		return fmt.Sprintf("%d/%d", binary.BigEndian.Uint16(data[2:]), binary.BigEndian.Uint16(data[4:])), nil
	case "stik", "pgap":
		if len(data) != 1 {
			return "", io.ErrUnexpectedEOF
		}
		if key == "stik" && data[0] == 2 {
			return "audiobook", nil
		}
		if key == "pgap" && data[0] == 1 {
			return "on", nil
		}
		return fmt.Sprint(data[0]), nil
	}
	return string(data), nil
}

func Read(ctx context.Context, path string) (map[string][]string, []byte, error) {
	root, f, err := mp4.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	tags := map[string][]string{}
	var cover []byte
	err = root.Walk(ctx, []string{"moov", "udta", "meta", "ilst"}, func(list mp4.Box) error {
		return list.Each(ctx, 0, func(item mp4.Box) error {
			key := strings.Replace(item.Type, "\xa9", "©", 1)
			var domain, name string
			var values [][]byte
			err := item.Each(ctx, 0, func(child mp4.Box) error {
				data, err := child.Data()
				if err != nil {
					return err
				}
				if len(data) < 4 {
					return io.ErrUnexpectedEOF
				}
				switch child.Type {
				case "mean":
					domain = string(data[4:])
				case "name":
					name = string(data[4:])
				case "data":
					if len(data) < 8 {
						return io.ErrUnexpectedEOF
					}
					values = append(values, data[8:])
				}
				return nil
			})
			if err != nil {
				return err
			}
			if key == "----" {
				key = name
				if domain != "com.apple.iTunes" {
					key = domain + ":" + name
				}
			}
			for _, data := range values {
				if key == "covr" {
					if cover != nil {
						return errors.New("multiple covers")
					}
					cover = data
					continue
				}
				v, err := decode(key, data)
				if err != nil {
					return err
				}
				tags[key] = append(tags[key], v)
			}
			return nil
		})
	})
	return tags, cover, err
}
