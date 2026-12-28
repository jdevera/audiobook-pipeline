package intake

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media"
)

type Stage struct {
	Tools      media.Tools
	Unfinished Endings
}

func (Stage) Number() book.Stage { return book.Intake }
func (s Stage) Inputs(d *book.Document) string {
	data, _ := json.Marshal(struct {
		Rules      int
		Path, Mode string
		Unfinished Endings
	}{8, d.Source.Path, d.Source.Mode, s.Unfinished})
	return string(data)
}
func Kind(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3", ".m4b", ".m4a", ".mp4", ".aac", ".flac", ".ogg", ".oga", ".opus", ".wma", ".wav":
		return "audio"
	case ".pdf", ".epub", ".cue":
		return strings.ToLower(filepath.Ext(path)[1:])
	case ".jpg", ".jpeg", ".png":
		return "image"
	case ".txt", ".md", ".nfo":
		return "text"
	default:
		return "other"
	}
}
func (s Stage) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	src := book.Source{Path: d.Source.Path, Mode: d.Source.Mode}
	hashes := map[string]string{}
	if err := (operations{rename: os.Rename, hashes: hashes, unfinished: s.Unfinished}).transfer(ctx, dir, src, note); err != nil {
		return book.Result{}, err
	}
	entries, err := scan(filepath.Join(dir, "source"))
	if err != nil {
		return book.Result{}, err
	}
	var files []book.SourceFile
	var tags []map[string]string
	pictures := map[string]int{} // stream index of each file's picture
	for _, e := range entries {
		if e.info.IsDir() || strings.HasPrefix(e.name, ".") || strings.Contains(e.name, "/.") {
			continue
		}
		k := Kind(e.name)
		if k != "audio" {
			src.Sides = append(src.Sides, book.SideFile{Path: e.name, Kind: k})
			continue
		}
		sum, ok := hashes[e.name]
		if !ok {
			sum, err = digest(ctx, e.path, io.Discard)
			if err != nil {
				return book.Result{}, err
			}
		}
		f := book.SourceFile{Path: e.name, Size: e.info.Size(), SHA256: sum}
		info, err := s.Tools.Probe(ctx, e.path)
		switch {
		case errors.Is(err, media.ErrNotAudio):
			f.Ignored = "unreadable"
			if f.Size == 0 {
				f.Ignored = "empty"
			}
		case err != nil:
			return book.Result{}, err
		default:
			tags = append(tags, info.Tags)
			f.Codec = info.Codec
			f.Profile = info.Profile
			f.Title = fileTitle(e.name, info.Title)
			f.Album = info.Album
			f.BitrateK = info.BitrateK
			f.SampleRate = info.SampleRate
			f.Channels = info.Channels
			f.Disc = info.Disc
			f.Track = info.Track
			f.Duration = info.Duration
			f.Chapters = info.Chapters
			if info.HasPicture {
				pictures[f.Path] = info.Picture
			}
		}
		files = append(files, f)
	}
	playable, ignored, err := filter(files)
	if err != nil {
		return book.Result{}, err
	}
	ordered, clear := SortFiles(playable)
	if !clear {
		ordered, err = order(filepath.Join(dir, "order.txt"), ordered, approved)
		if err != nil {
			return book.Result{}, err
		}
	}
	src.Tags = FindClues(tags, src.Path)
	for _, tag := range tags {
		if tag["edit_note"] != "" {
			src.EditNote = tag["edit_note"]
			break
		}
	}
	src.Files = append(src.Files, ordered...)
	src.Files = append(src.Files, ignored...)
	if err = s.covers(ctx, dir, &src, pictures, note); err != nil {
		return book.Result{}, err
	}
	d.Source = src
	if !approved {
		if albums, several := LooksLikeSeveral(ordered); several {
			msg := "several albums: " + strings.Join(albums, ", ")
			if !clear {
				msg += "; check order.txt, then approve"
			}
			return book.Result{Outcome: book.NeedsYou, Message: msg}, nil
		}
		if !clear {
			return book.Result{Outcome: book.NeedsYou, Message: "check order.txt, then approve"}, nil
		}
	}
	return book.Result{Outcome: book.Done, Message: summary(src, ordered)}, nil
}
func filter(files []book.SourceFile) (playable, ignored []book.SourceFile, err error) {
	names := map[string]bool{}
	seen := map[string]string{}
	for _, f := range files {
		if f.Ignored == "" {
			names[filepath.Base(f.Path)] = true
		}
	}
	for _, f := range files {
		if f.Ignored != "" && !names[filepath.Base(f.Path)] {
			return nil, nil, fmt.Errorf("%s: %s", f.Ignored, f.Path)
		}
		if first, ok := seen[f.SHA256]; ok {
			f.Ignored = "duplicate of " + first
		}
		if f.Ignored != "" {
			ignored = append(ignored, f)
			continue
		}
		seen[f.SHA256] = f.Path
		playable = append(playable, f)
	}
	if len(playable) == 0 {
		return nil, nil, errors.New("no audio files")
	}
	return playable, ignored, nil
}
func summary(src book.Source, files []book.SourceFile) string {
	format := strings.ToUpper(filepath.Ext(files[0].Path)[1:])
	var duration float64
	chapters := 0
	for _, f := range files {
		duration += f.Duration
		chapters += len(f.Chapters)
		if !strings.EqualFold(filepath.Ext(f.Path)[1:], format) {
			format = "file"
		}
	}
	if len(files) > 1 {
		format += "s"
	}
	msg := fmt.Sprintf("%d %s, %.1f h", len(files), format, duration/3600)
	if duration < 3600 {
		msg = fmt.Sprintf("%d %s, %.1f min", len(files), format, duration/60)
	}
	if chapters == 0 {
		msg += ", no chapters"
	} else {
		msg += fmt.Sprintf(", %d chapters", chapters)
	}
	if len(src.Covers) > 0 {
		msg += ", cover found"
	}
	if n := len(src.Files) - len(files); n > 0 {
		msg += fmt.Sprintf(", %d ignored", n)
	}
	return msg
}
func (s Stage) covers(ctx context.Context, dir string, src *book.Source, pictures map[string]int, note func(string)) error {
	folder := filepath.Join(dir, "gathered", "covers")
	if err := os.MkdirAll(folder, 0777); err != nil { // #nosec G301 -- The umask controls access to shared working folders.
		return err
	}
	seen := map[[32]byte]bool{}
	save := func(from string, data []byte) error {
		img, w, h, err := media.RepairImage(data)
		if err != nil {
			if note != nil {
				note("skipped damaged cover: " + from)
			}
			return nil
		}
		key := sha256.Sum256(img)
		if seen[key] {
			return nil
		}
		seen[key] = true
		name := fmt.Sprintf("gathered/covers/%d", len(src.Covers)+1)
		if err = book.WriteFile(filepath.Join(dir, name), img); err != nil {
			return err
		}
		src.Covers = append(src.Covers, book.Cover{File: name, From: from, Width: w, Height: h})
		return nil
	}
	for _, f := range src.Files {
		stream, ok := pictures[f.Path]
		if f.Ignored != "" || !ok {
			continue
		}
		data, err := s.Tools.Picture(ctx, filepath.Join(dir, "source", f.Path), stream)
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				return err
			}
			data = nil
		}
		if err = save(f.Path, data); err != nil {
			return err
		}
	}
	for _, f := range src.Sides {
		if f.Kind != "image" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, "source", f.Path))
		if err != nil {
			return err
		}
		if err = save(f.Path, data); err != nil {
			return err
		}
	}
	return nil
}
