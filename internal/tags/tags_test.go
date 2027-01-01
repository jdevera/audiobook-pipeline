package tags

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
)

func atom(kind string, payload []byte) []byte {
	data := binary.BigEndian.AppendUint32(nil, uint32(len(payload)+8))
	return append(append(data, kind...), payload...)
}

func multi(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// ffmpeg puts moov last, leaving packet offsets intact when ilst grows.
	pos := bytes.Index(data, []byte("ilst"))
	if pos < 0 {
		t.Fatal("missing ilst")
	}
	value := func(s string) []byte { return atom("data", append([]byte{0, 0, 0, 1, 0, 0, 0, 0}, s...)) }
	old := atom("\xa9wrt", append(value("Old narrator"), value("Second narrator")...))
	old = append(old, atom("\xa9cmt", value("foreign"))...)
	for _, name := range []string{"moov", "udta", "meta", "ilst"} {
		at := bytes.Index(data, []byte(name)) - 4
		if at < 0 {
			t.Fatal(name)
		}
		binary.BigEndian.PutUint32(data[at:], binary.BigEndian.Uint32(data[at:])+uint32(len(old)))
	}
	data = bytes.Join([][]byte{data[:pos+4], old, data[pos+4:]}, nil)
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestReadLarge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sparse.m4b")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	const size = 5 << 30
	f.Write(binary.BigEndian.AppendUint64([]byte{0, 0, 0, 1, 'm', 'd', 'a', 't'}, size))
	f.Seek(size, 0)
	f.Write(atom("moov", atom("udta", atom("meta", append(make([]byte, 4), atom("ilst", atom("\xa9nam", atom("data", append([]byte{0, 0, 0, 1, 0, 0, 0, 0}, "Title"...))))...)))))
	f.Close()
	got, _, err := Read(t.Context(), path)
	if err != nil || !reflect.DeepEqual(got["©nam"], []string{"Title"}) {
		t.Fatal(got, err)
	}
	if err = os.Truncate(path, size+10); err != nil {
		t.Fatal(err)
	}
	if _, _, err = Read(t.Context(), path); err == nil {
		t.Fatal("accepted truncated box")
	}
}

func TestWrite(t *testing.T) {
	program := os.Getenv("ABP_ATOMICPARSLEY")
	if program == "" {
		program = "AtomicParsley"
	}
	if _, err := exec.LookPath(program); err != nil {
		if os.Getenv("ABP_REQUIRE_TOOLS") != "" {
			t.Fatal(err)
		}
		t.Skip("AtomicParsley missing")
	}
	dir := t.TempDir()
	path := mediatest.Tone(t, dir, "book.m4b", mediatest.ToneOpts{Seconds: 12, Tags: map[string]string{"artist": "Old author", "title": "Old"}})
	multi(t, path)
	before, _, err := Read(t.Context(), path)
	if err != nil || !reflect.DeepEqual(before["©wrt"], []string{"Old narrator", "Second narrator"}) {
		t.Fatal(before, err)
	}
	packets := func() string {
		t.Helper()
		b, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-map", "0:a:0", "-c", "copy", "-f", "hash", "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	audio := packets()
	cover := filepath.Join(dir, "cover.jpg")
	var imageBytes bytes.Buffer
	jpeg.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 100, 100)), nil)
	os.WriteFile(cover, imageBytes.Bytes(), 0600)
	desc := strings.Repeat("á", 5000)
	d := &book.Document{ID: "b1234567", Source: book.Source{EditNote: "kept"}, Details: &book.Details{Title: "-Élan \"quoted\"", Subtitle: "A subtitle", FileUnder: "A", Credits: []book.Credit{{Role: "author", Name: "A"}, {Role: "author", Name: "B"}, {Role: "narrator", Name: "C; D"}, {Role: "narrator", Name: "E"}, {Role: "translator", Name: "F"}}, Genres: []string{"A, B", "C"}, Language: "es", Publisher: "Press", ReleaseDate: "2020-01-02", OriginalYear: 2019, Description: desc, Series: []book.Series{{Name: "Series", Position: "1"}}, Audible: &book.Audible{ASIN: "B002V0Q3UI", Store: "uk"}}}
	d.Details.SortTitle = "Custom order"
	want := map[string]string{"©nam": d.Details.Title, "©alb": d.Details.Title, "aART": "A", "©ART": "A, B", "©wrt": "C; D; E", "©gen": "A, B; C", "©day": "2020-01-02", "ldes": desc, "©grp": "Series, Book #1", "soal": "Custom order", "trkn": "1/1", "disk": "1/1", "stik": "audiobook", "pgap": "on", "SUBTITLE": "A subtitle", "ASIN": "B002V0Q3UI", "WWWAUDIOFILE": "https://www.audible.co.uk/pd/B002V0Q3UI", "LANGUAGE": "Spanish", "PUBLISHER": "Press", "TRANSLATOR": "F", "SERIES": "Series", "SERIES-PART": "1", "ORIGINALDATE": "2019", "EDIT_NOTE": "kept", "ABP_ID": d.ID}
	if err = (Writer{Program: program}).Write(t.Context(), path, For(d), cover); err != nil {
		t.Fatal(err)
	}
	got, img, err := Read(t.Context(), path)
	if err != nil || !bytes.Equal(img, imageBytes.Bytes()) || packets() != audio {
		t.Fatal(err, len(img))
	}
	for k, v := range want {
		if !reflect.DeepEqual(got[k], []string{v}) {
			t.Errorf("%s: %q", k, got[k])
		}
		delete(got, k)
	}
	if len(got) != 0 {
		t.Fatal(got)
	}
}

func TestEmptyAndLong(t *testing.T) {
	d := &book.Document{ID: "id", Details: &book.Details{Title: strings.Repeat("á", 255), Genres: []string{"One", strings.Repeat("a", 255)}}}
	for _, v := range For(d) {
		if v.Value == "" || v.Atom == "©gen" && v.Value != "One" {
			t.Fatal(v)
		}
	}
}

func TestLong(t *testing.T) {
	program := os.Getenv("ABP_ATOMICPARSLEY")
	if program == "" {
		program = "AtomicParsley"
	}
	if _, err := exec.LookPath(program); err != nil {
		if os.Getenv("ABP_REQUIRE_TOOLS") != "" {
			t.Fatal(err)
		}
		t.Skip("AtomicParsley missing")
	}
	path := mediatest.Tone(t, t.TempDir(), "book.m4b", mediatest.ToneOpts{})
	d := &book.Document{ID: "id", Details: &book.Details{Title: strings.Repeat("á", 255), Publisher: strings.Repeat("x", 500), Genres: []string{"One", strings.Repeat("a", 255)}}}
	var notes []string
	list := WithNotes(d, func(s string) { notes = append(notes, s) })
	if len(notes) != 1 {
		t.Fatal(notes)
	}
	if err := (Writer{Program: program}).Write(t.Context(), path, list, ""); err != nil {
		t.Fatal(err)
	}
	got, _, err := Read(t.Context(), path)
	if err != nil || !reflect.DeepEqual(got["©nam"], []string{d.Details.Title}) || !reflect.DeepEqual(got["PUBLISHER"], []string{d.Details.Publisher}) || len(got) != len(list) {
		t.Fatal(err, got)
	}
	d.Details.Title += "x"
	if err = (Writer{Program: program}).Write(t.Context(), path, For(d), ""); err == nil {
		t.Fatal("long title silently cut")
	}
}
