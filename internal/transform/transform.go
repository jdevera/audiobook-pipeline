package transform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/media"
)

type Stage struct {
	Tools   media.Tools
	Limits  Limits
	encoder string
	encode  func(context.Context, []string, string, media.Target, func(media.Progress)) ([]float64, []media.Decoding, error)
}

func (Stage) Number() book.Stage { return book.Transform }
func (s Stage) Inputs(d *book.Document) string {
	type audioFile struct {
		Path, SHA256, Codec, Profile   string
		BitrateK, SampleRate, Channels int
		Duration                       float64
		Title                          string
		Chapters                       []book.Chapter
	}
	var files []audioFile
	for _, f := range d.Source.Files {
		if f.Ignored == "" {
			files = append(files, audioFile{f.Path, f.SHA256, f.Codec, f.Profile, f.BitrateK, f.SampleRate, f.Channels, f.Duration, f.Title, f.Chapters})
		}
	}
	var cues []string
	for _, side := range d.Source.Sides {
		if side.Kind == "cue" {
			cues = append(cues, side.Path)
		}
	}
	b, _ := json.Marshal(struct {
		Rules  int
		Files  []audioFile
		Cues   []string
		Limits Limits
	}{6, files, cues, s.Limits})
	return string(b)
}
func keep(ctx context.Context, src, dest string) error { return keepWith(ctx, src, dest, os.Link) }
func keepWith(ctx context.Context, src, dest string, link func(string, string) error) error {
	err := link(src, dest)
	if !files.Unsupported(err) {
		return err
	}
	_, err = files.Copy(ctx, src, dest)
	return err
}
func playable(d *book.Document) []book.SourceFile {
	var files []book.SourceFile
	for _, file := range d.Source.Files {
		if file.Ignored == "" {
			files = append(files, file)
		}
	}
	return files
}
func (s Stage) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	return s.RunWithProgress(ctx, dir, d, approved, note, nil)
}
func (s Stage) RunWithProgress(ctx context.Context, dir string, d *book.Document, approved bool, note, live func(string)) (book.Result, error) {
	started := time.Now()
	files := playable(d)
	var paths []string
	for _, file := range files {
		if !filepath.IsLocal(file.Path) {
			return book.Result{}, fmt.Errorf("invalid source path: %s", file.Path)
		}
		paths = append(paths, filepath.Join(dir, "source", file.Path))
	}
	if len(files) == 0 {
		return book.Result{}, errors.New("no audio files")
	}
	plan := MakePlan(files, s.Limits)
	p := progress{start: started, tracks: len(files), report: live}
	for _, file := range files {
		p.total += file.Duration
	}
	var report func(media.Progress)
	if live != nil {
		report = func(v media.Progress) { p.update(time.Now(), v) }
	}
	starts := make([]float64, len(paths))
	var total float64
	var err error
	var lost []string
	dest := filepath.Join(dir, "book.m4b")
	tmp := dest + ".partial"
	if approved && d.Audio != nil && d.Audio.File == "book.m4b.partial" && d.Chapters != nil {
		if err = ctx.Err(); err != nil {
			return book.Result{}, err
		}
		if err = os.Rename(tmp, dest); err != nil {
			return book.Result{}, err
		}
		d.Audio.File = "book.m4b"
		plan.Target.Encoder = d.Audio.Encoder
		return book.Result{Outcome: book.Done, Message: message(plan, files, *d.Chapters)}, nil
	}
	for _, path := range []string{tmp, tmp + ".partial"} {
		if err = os.Remove(path); err != nil && !os.IsNotExist(err) {
			return book.Result{}, err
		}
	}
	switch plan.Kind {
	case "keep":
		err = keep(ctx, paths[0], tmp)
	case "copy":
		starts, total, err = s.Tools.JoinCopyMeasured(ctx, paths, tmp, report)
	case "encode":
		plan.Target.Encoder = s.encoder
		if plan.Target.Encoder == "" {
			plan.Target.Encoder, err = s.Tools.PickEncoder(ctx)
			if err != nil {
				return book.Result{}, err
			}
		}
		encode := s.encode
		if encode == nil {
			encode = s.Tools.Encode
		}
		var decoded []media.Decoding
		starts, decoded, err = encode(ctx, paths, tmp, plan.Target, report)
		if err != nil {
			return book.Result{}, err
		}
		for i, v := range decoded {
			total += v.Seconds
			if v.Count > 0 {
				if note != nil {
					note(fmt.Sprintf("%s: %d decode errors: %s", files[i].Path, v.Count, strings.Join(v.Messages, " | ")))
				}
				if files[i].Duration-v.Seconds > 1 {
					lost = append(lost, files[i].Path)
				}
			}
		}
	}
	if err != nil {
		return book.Result{}, err
	}
	duration := total
	if plan.Kind != "keep" {
		if live != nil {
			live(fmt.Sprintf("validating %s of audio · %s elapsed", clock(total), time.Since(started).Round(time.Second)))
		}
		duration, err = s.Tools.DecodedSeconds(ctx, tmp)
		if err != nil {
			return book.Result{}, err
		}
		if math.Abs(duration-total) > .1 {
			return book.Result{}, fmt.Errorf("length mismatch: got %.3f s, expected %.3f s", duration, total)
		}
	}
	info, err := s.Tools.Probe(ctx, tmp)
	if err != nil {
		return book.Result{}, err
	}
	if plan.Target.Encoder == "aac" {
		if math.Abs(info.Duration-total) > 1e-6 {
			return book.Result{}, fmt.Errorf("length mismatch: stream %.6f s, expected %.6f s", info.Duration, total)
		}
		duration = total
	}
	if plan.Kind == "keep" {
		duration = info.Duration
	}
	var cue []book.Chapter
	if len(files) == 1 && len(files[0].Chapters) <= 1 {
		for _, side := range d.Source.Sides {
			if side.Kind != "cue" {
				continue
			}
			if !filepath.IsLocal(side.Path) {
				return book.Result{}, fmt.Errorf("invalid CUE path: %s", side.Path)
			}
			data, err := os.ReadFile(filepath.Join(dir, "source", side.Path))
			if err != nil {
				return book.Result{}, err
			}
			cue, err = media.ParseCue(data)
			if err != nil {
				return book.Result{}, fmt.Errorf("%s: %w", side.Path, err)
			}
			break
		}
	}
	chapters := SourceChapters(files, starts, cue)
	list := chapters.List[:0]
	for _, ch := range chapters.List {
		if ch.Start >= duration {
			if note != nil {
				note("dropped chapter past the end: " + ch.Title)
			}
			continue
		}
		list = append(list, ch)
	}
	chapters.List = list
	chapters.Regular = IsRegular(list)
	if err = ctx.Err(); err != nil {
		return book.Result{}, err
	}
	d.Audio = &book.Audio{File: "book.m4b", Codec: info.Codec, Encoder: plan.Target.Encoder, BitrateK: info.BitrateK, SampleRate: info.SampleRate, Channels: info.Channels, Duration: duration, Reencoded: plan.Kind == "encode"}
	d.Chapters = &chapters
	if len(lost) > 0 && !approved {
		d.Audio.File = "book.m4b.partial"
		return book.Result{Outcome: book.NeedsYou, Message: "lost more than a second: " + strings.Join(lost, ", ")}, nil
	}
	if err = os.Rename(tmp, dest); err != nil {
		return book.Result{}, err
	}
	stat, err := os.Stat(dest)
	if err != nil {
		return book.Result{}, err
	}
	msg := fmt.Sprintf("%s, %s in %s", message(plan, files, chapters), size(stat.Size()), time.Since(started).Round(time.Millisecond))
	return book.Result{Outcome: book.Done, Message: msg}, nil
}
func message(p Plan, files []book.SourceFile, c book.Chapters) string {
	msg := "kept as it is"
	if p.Kind != "keep" {
		verb := "joined"
		if len(files) == 1 {
			verb = "converted"
		}
		msg = verb + " " + book.FileCount(files)
		if p.Kind == "encode" {
			layout := "mono"
			if p.Target.Channels == 2 {
				layout = "stereo"
			}
			msg += fmt.Sprintf(", %dk %s, %s", p.Target.BitrateK, layout, p.Target.Encoder)
		} else {
			msg += ", without encoding"
		}
	}
	switch c.Origin {
	case "file_joins":
		msg += fmt.Sprintf(", %d file marks", len(c.List))
	case "none":
		msg += ", no chapters"
	default:
		msg += fmt.Sprintf(", %d chapters", len(c.List))
	}
	if c.Regular {
		msg += ", regular marks: not real chapters"
	}
	return msg
}
