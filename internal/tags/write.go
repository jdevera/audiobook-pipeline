package tags

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/mp4"
)

type Writer struct{ Program string }

var flags = map[string]string{"©nam": "--title", "©alb": "--album", "aART": "--albumArtist", "©ART": "--artist", "©wrt": "--composer", "©gen": "--genre", "©day": "--year", "ldes": "--longdesc", "©grp": "--grouping", "trkn": "--tracknum", "disk": "--disk", "stik": "--stik", "pgap": "--gapless"}

func (w Writer) Write(ctx context.Context, path string, tags []Tag, cover string) error {
	dir, err := os.MkdirTemp(filepath.Dir(path), ".tags-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	candidate := filepath.Join(dir, "book.m4b")
	input := "input.m4b"
	if _, err = files.Copy(ctx, path, filepath.Join(dir, input)); err != nil {
		return err
	}
	program := w.Program
	if program == "" {
		program = "AtomicParsley"
	}
	run := func(args ...string) error {
		cmd := exec.CommandContext(ctx, program, append([]string{input}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("%s: %w: %s", program, err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	var args, free []string
	patch := false
	for _, tag := range tags {
		if tag.Value == "" {
			continue
		}
		if tag.Atom != "----" && tag.Atom != "ldes" && utf8.RuneCountInString(tag.Value) > 255 {
			return fmt.Errorf("%s exceeds 255 characters", tag.Atom)
		}
		switch tag.Atom {
		case "----":
			if tag.Name == "SERIES-PART" {
				tag.Name = "SERIES_PART"
				patch = true
			}
			free = append(free, "--rDNSatom", tag.Value, "name="+tag.Name, "domain=com.apple.iTunes")
		case "soal":
			args = append(args, "--sortOrder", "album", tag.Value)
		case "pgap":
			args = append(args, "--gapless", "true")
		case "stik":
			args = append(args, "--stik", "Audiobook")
		default:
			flag := flags[tag.Atom]
			if flag == "" {
				return fmt.Errorf("unknown tag %q", tag.Atom)
			}
			args = append(args, flag, tag.Value)
		}
	}
	args = append(args, free...)
	if cover != "" {
		if _, err = files.Copy(ctx, cover, filepath.Join(dir, "cover.jpg")); err != nil {
			return err
		}
		args = append(args, "--artwork", "cover.jpg")
	}
	// Clearing individual tags can move a second value into the preceding tag.
	if err := run("--metaEnema", "--output", "book.m4b"); err != nil {
		return err
	}
	input = "book.m4b"
	if err := run(append(args, "--overWrite")...); err != nil {
		return err
	}
	if patch {
		if err := fixSeries(ctx, candidate); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(candidate, path)
}

// AtomicParsley rejects hyphens in reverse DNS names. The equal-length
// replacement leaves all box sizes and media offsets intact.
func fixSeries(ctx context.Context, path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	root := mp4.Box{File: f, Size: info.Size()}
	count := 0
	err = root.Walk(ctx, []string{"moov", "udta", "meta", "ilst", "----", "name"}, func(b mp4.Box) error {
		data, err := b.Data()
		if err != nil {
			return err
		}
		if len(data) >= 4 && string(data[4:]) == "SERIES_PART" {
			count++
			_, err = f.WriteAt([]byte("SERIES-PART"), b.Offset+4)
		}
		return err
	})
	if err == nil && count != 1 {
		return fmt.Errorf("missing SERIES-PART")
	}
	return err
}
