package book

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/jdevera/audiobook-pipeline/schema"
)

func TestParseStage(t *testing.T) {
	for s, w := range map[string]Stage{"010": Intake, "10": Intake, "intake": Intake, "INTAKE": Intake, "ready check": 60, "011": 0, "": 0} {
		got, e := ParseStage(s)
		if got != w || (e != nil) != (w == 0) {
			t.Fatal(s, got, e)
		}
	}
}
func TestFolderName(t *testing.T) {
	for _, s := range []string{"A/B\nC", strings.Repeat("é", 200)} {
		n := FolderName("b1234567", s)
		if len(n) > 100 || !utf8.ValidString(n) || strings.ContainsAny(n, "/\n") {
			t.Fatal(n)
		}
	}
}
func full() *Document {
	return &Document{Version: 1, ID: "babcdefg", TitleGuess: "X", Source: Source{Path: "X", Mode: "copy", Files: []SourceFile{{Path: "x", Chapters: []Chapter{{Title: "One"}}}}, Sides: []SideFile{{Kind: "pdf"}}, Covers: []Cover{{Width: 1}}}, Audio: &Audio{File: "book.m4b"}, Chapters: &Chapters{Origin: "embedded", List: []Chapter{{Title: "One"}}}}
}
func TestDocumentRoundTrip(t *testing.T) {
	p := t.TempDir() + "/a"
	d := full()
	if e := d.Save(p); e != nil {
		t.Fatal(e)
	}
	got, e := Load(p)
	if e != nil || !reflect.DeepEqual(d, got) {
		t.Fatal(got, e)
	}
	if _, e = os.Stat(p + ".partial"); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
func TestKeepsUnknownKeys(t *testing.T) {
	p := t.TempDir() + "/a"
	os.WriteFile(p, []byte(`{"version":1,"future":{"x":42}}`), 0600)
	d, e := Load(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = d.Save(p); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(p)
	var m map[string]any
	json.Unmarshal(b, &m)
	if !reflect.DeepEqual(m["future"], map[string]any{"x": float64(42)}) {
		t.Fatal(m)
	}
}
func TestLoadRejects(t *testing.T) {
	p := t.TempDir() + "/a"
	for _, s := range []string{"{", "{}", `{"version":2}`} {
		os.WriteFile(p, []byte(s), 0600)
		if _, e := Load(p); e == nil || !strings.Contains(e.Error(), p) {
			t.Fatal(e)
		}
	}
}
func TestDocumentMatchesSchema(t *testing.T) {
	s, e := jsonschema.NewCompiler().Compile("../../schema/audiobook-v1.schema.json")
	if e != nil {
		t.Fatal(e)
	}
	b, e := json.Marshal(full())
	if e != nil {
		t.Fatal(e)
	}
	var v any
	json.Unmarshal(b, &v)
	if e = s.Validate(v); e != nil {
		t.Fatal(e)
	}
}
func TestStepOneDocument(t *testing.T) {
	d, err := Load("testdata/step-1.json")
	if err != nil {
		t.Fatal(err)
	}
	ignored := 0
	for _, f := range d.Source.Files {
		if f.Ignored != "" {
			ignored++
		}
	}
	if d.Source.Tags != (Clues{}) || !strings.HasPrefix(d.TitleGuess, "Emotional First Aid") || len(d.Source.Files) != 20 || ignored != 10 || d.Audio == nil || d.Audio.Duration != 32710.781333333332 || d.Chapters == nil || d.Chapters.Origin != "file_joins" || len(d.Chapters.List) != 10 {
		t.Fatal("unexpected Step 1 record")
	}
}
func TestStepTwoDocument(t *testing.T) {
	d, err := Load("testdata/step-2.json")
	if err != nil {
		t.Fatal(err)
	}
	if d.Details == nil || d.Details.Audible != nil || d.Details.FileUnder != "Alex Stone" || d.FinalChapters == nil || len(d.FinalChapters.List) != 2 || d.FinalChapters.List[1].Lead != .4 || d.Corrections["edition"].Value != "none" {
		t.Fatal(d)
	}
	s, err := jsonschema.NewCompiler().Compile("../../schema/audiobook-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	json.Unmarshal(data, &v)
	if err = s.Validate(v); err != nil {
		t.Fatal(err)
	}
}

func TestStepThreeDocument(t *testing.T) {
	raw, err := os.ReadFile("testdata/step-3.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = schema.ValidateLibrary(raw); err != nil {
		t.Fatal(err)
	}
	d, err := Decode(raw)
	if err != nil || d.Details.Title != "A Short Walk" || d.Audio.File != "A Short Walk.m4b" || len(d.FinalChapters.List) != 2 {
		t.Fatal(d, err)
	}
	var object map[string]any
	json.Unmarshal(raw, &object)
	object["source"] = map[string]any{}
	bad, _ := json.Marshal(object)
	if schema.ValidateLibrary(bad) == nil {
		t.Fatal("working document accepted")
	}
}
