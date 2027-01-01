package book

import (
	"encoding/json"
	"fmt"
	"os"
)

type Document struct {
	Version         int                   `json:"version"`
	ID              string                `json:"id"`
	TitleGuess      string                `json:"title_guess"`
	Source          Source                `json:"source"`
	Audio           *Audio                `json:"audio,omitempty"`
	Chapters        *Chapters             `json:"chapters,omitempty"`
	Editions        []Edition             `json:"editions,omitempty"`
	Proposals       []*Details            `json:"proposals,omitempty"`
	Details         *Details              `json:"details,omitempty"`
	Credentials     *Credentials          `json:"credentials,omitempty"`
	ChapterSettings *ChapterSettings      `json:"chapter_settings,omitempty"`
	ChapterOverride *ChapterSettings      `json:"chapter_override,omitempty"`
	FinalChapters   *FinalChapters        `json:"final_chapters,omitempty"`
	Corrections     map[string]Correction `json:"corrections,omitempty"`
	unknown         map[string]json.RawMessage
}
type Source struct {
	EditNote string       `json:"edit_note,omitempty"`
	Tags     Clues        `json:"tags"`
	Path     string       `json:"path"`
	Mode     string       `json:"mode"`
	Files    []SourceFile `json:"files"`
	Sides    []SideFile   `json:"sides"`
	Covers   []Cover      `json:"covers"`
}
type SourceFile struct {
	Tags       map[string]string `json:"tags,omitempty"`
	Profile    string            `json:"profile,omitempty"`
	Path       string            `json:"path"`
	SHA256     string            `json:"sha256"`
	Codec      string            `json:"codec"`
	Title      string            `json:"title"`
	Album      string            `json:"album"`
	Size       int64             `json:"size"`
	BitrateK   int               `json:"bitrate_k"`
	SampleRate int               `json:"sample_rate"`
	Channels   int               `json:"channels"`
	Disc       int               `json:"disc"`
	Track      int               `json:"track"`
	Duration   float64           `json:"duration"`
	Chapters   []Chapter         `json:"chapters"`
	Ignored    string            `json:"ignored"`
}
type Audio struct {
	File       string  `json:"file"`
	Codec      string  `json:"codec"`
	Encoder    string  `json:"encoder"`
	BitrateK   int     `json:"bitrate_k"`
	SampleRate int     `json:"sample_rate"`
	Channels   int     `json:"channels"`
	Duration   float64 `json:"duration"`
	Reencoded  bool    `json:"reencoded"`
}
type ChapterSettings struct {
	RetrySeconds      float64 `json:"retry_seconds,omitempty"`
	ClipSeconds       float64 `json:"clip_seconds"`
	TitlePauseSeconds float64 `json:"title_pause_seconds"`
}

func (s ChapterSettings) Validate() error {
	if !(s.ClipSeconds >= 5 && s.ClipSeconds <= 45) {
		return fmt.Errorf("use a clip length between 5 and 45 seconds")
	}
	if !(s.TitlePauseSeconds >= .25 && s.TitlePauseSeconds <= 5) {
		return fmt.Errorf("use a title pause between 0.25 and 5 seconds")
	}
	return nil
}

type Chapters struct {
	Origin  string    `json:"origin"`
	Regular bool      `json:"regular"`
	List    []Chapter `json:"list"`
}
type Chapter struct {
	Start       float64 `json:"start"`
	Title       string  `json:"title"`
	SourceTitle string  `json:"source_title,omitempty"`
}
type Cover struct {
	File   string `json:"file"`
	From   string `json:"from,omitempty"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}
type SideFile struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}
type fields Document

func Load(path string) (*Document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	d, err := Decode(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}
func Decode(data []byte) (*Document, error) {
	var d Document
	var err error
	if err = json.Unmarshal(data, &d); err != nil {
		return nil, err
	}
	if d.Version != 1 {
		return nil, fmt.Errorf("unsupported version %d", d.Version)
	}
	var extra map[string]json.RawMessage
	if err = json.Unmarshal(data, &extra); err != nil {
		return nil, err
	}
	for _, key := range []string{"version", "id", "title_guess", "source", "audio", "chapters", "editions", "proposals", "corrections", "details", "credentials", "chapter_settings", "chapter_override", "final_chapters"} {
		delete(extra, key)
	}
	if len(extra) > 0 {
		d.unknown = extra
	}
	return &d, nil
}
func (d Document) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(fields(d))
	if err != nil || len(d.unknown) == 0 {
		return data, err
	}
	var m map[string]json.RawMessage
	if err = json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	for k, v := range d.unknown {
		m[k] = v
	}
	return json.Marshal(m)
}
func (d *Document) Save(path string) error {
	if d.Version != 1 {
		return fmt.Errorf("%s: unsupported version %d", path, d.Version)
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(path, append(data, '\n'))
}
func WriteFile(path string, data []byte) error {
	tmp := path + ".partial"
	if err := os.WriteFile(tmp, data, 0666); err != nil { // #nosec G302 G306 -- The umask controls access to shared working files.
		return err
	}
	return os.Rename(tmp, path)
}

type Clues struct {
	AuthorCredit   string `json:"author_credit,omitempty"`
	NarratorCredit string `json:"narrator_credit,omitempty"`
	Title          string `json:"title"`
	Author         string `json:"author"`
	Narrator       string `json:"narrator"`
	Year           string `json:"year"`
	Language       string `json:"language"`
	ASIN           string `json:"asin"`
	Store          string `json:"store"`
}
type FinalChapter struct {
	Chapter
	Lead  float64 `json:"lead"`
	Heard string  `json:"heard"`
	Doubt string  `json:"doubt"`
}
type FinalChapters struct {
	Reason string         `json:"reason,omitempty"`
	Origin string         `json:"origin"`
	List   []FinalChapter `json:"list"`
}
