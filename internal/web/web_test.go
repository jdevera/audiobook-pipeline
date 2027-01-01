package web

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/check"
	"github.com/jdevera/audiobook-pipeline/internal/history"
	"github.com/jdevera/audiobook-pipeline/internal/journal"

	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/service"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

func TestLibraryCheckPage(t *testing.T) {
	w := httptest.NewRecorder()
	render(w, data{Library: true, Check: &check.Report{
		Books: 2, Different: 1, Items: []check.Item{{ID: "one", Title: "Spin", Differences: []string{"Cover differs"}}},
	}})
	for _, want := range []string{"Library check", "2 books", "Cover differs", "/books/one", "href=\"/authors\""} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestActivityDates(t *testing.T) {
	w := httptest.NewRecorder()
	render(w, data{Tab: "activity", Detail: &service.Detail{Book: book.Book{ID: "test"}, Events: []journal.Event{
		{At: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC), Stage: book.Match, Kind: "approved", Message: "Approved match"},
		{At: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC), Stage: book.ChaptersStage, Kind: "started"},
	}}})
	for _, want := range []string{"31 Dec 2026", "1 Jan 2027", "?phase=match", "Approved match"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestBookChapterTable(t *testing.T) {
	doc := &book.Document{
		Audio: &book.Audio{Duration: 65.5},
		FinalChapters: &book.FinalChapters{List: []book.FinalChapter{
			{Chapter: book.Chapter{Title: "Opening"}},
			{Chapter: book.Chapter{Title: "Closing", Start: 15.25}},
		}},
	}
	w := httptest.NewRecorder()
	render(w, data{Tab: "details", Detail: &service.Detail{Book: book.Book{ID: "test"}, Document: doc}})
	for _, want := range []string{"<table", "00:00:15</td>", "00:00:50</td>", "Closing"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing chapter table content %q", want)
		}
	}
}

type libraryList struct{ authorList }

func (libraryList) Library(context.Context) ([]service.LibraryBook, error) {
	return []service.LibraryBook{
		{ID: "one", Title: "The Garden", SortTitle: "Garden", Duration: 120, Authors: []book.Credit{{Role: "author", Name: "Alex Stone"}}},
		{ID: "two", Title: "Sunrise", SortTitle: "Sunrise", Duration: 60},
	}, nil
}

func TestLibraryViews(t *testing.T) {
	h := Handler(libraryList{})
	for _, tc := range []struct{ query, layout, first string }{
		{"", "libraryGrid", "The Garden"},
		{"?view=table&sort=duration", "dataTable", "Sunrise"},
		{"?view=table&sort=title&order=desc", "dataTable", "Sunrise"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/library"+tc.query, nil))
		body := w.Body.String()
		if !strings.Contains(body, ">Covers</a>") || !strings.Contains(body, ">Table</a>") {
			t.Error("view controls need visible labels")
		}
		if !strings.Contains(body, `href="/authors/btest">Alex Stone</a>`) {
			t.Error("missing author link")
		}
		if !strings.Contains(body, `aria-label="Covers"`) || !strings.Contains(body, `aria-label="Table"`) || !strings.Contains(body, `aria-label="Sort by"`) {
			t.Error("missing accessible library controls")
		}
		if tc.layout == "dataTable" && !strings.Contains(body, `src="/books/one/cover"`) {
			t.Error("missing table cover")
		}
		if w.Code != 200 || !strings.Contains(body, tc.layout) || !strings.Contains(body, "Covers") || !strings.Contains(body, "Table") ||
			(strings.Index(body, "The Garden") < strings.Index(body, "Sunrise")) != (tc.first == "The Garden") {
			t.Errorf("unexpected library layout or order for %q", tc.query)
		}
	}
}

type authorList struct{ service.Service }

func TestAuthorProfile(t *testing.T) {
	h := Handler(libraryList{})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/authors/btest", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "The Garden") || strings.Contains(w.Body.String(), "Sunrise") {
		t.Fatal("expected only the author's books")
	}
}

func (authorList) WorkerActive(context.Context) (bool, error) { return true, nil }

func (authorList) Authors(context.Context) ([]book.Author, error) {
	return []book.Author{{ID: "btest", Name: "Alex Stone", ASIN: "B001KD3HS8", Store: "uk", Bio: "Writer", Photo: []byte{0xff, 0xd8, 0xff}, Corrected: map[string]bool{"photo": true}}}, nil
}

func TestAuthorsPage(t *testing.T) {
	h := Handler(libraryList{})
	for _, path := range []string{"/authors", "/authors?view=table"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		body := w.Body.String()
		if !strings.Contains(body, `href="/authors/btest"`) || !strings.Contains(body, `src="/authors/btest/photo"`) ||
			!strings.Contains(body, `aria-label="Table"`) || strings.Contains(body, "<table") != strings.Contains(path, "table") {
			t.Errorf("missing author view or profile link for %s", path)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/authors/btest", nil))
	for _, want := range []string{"Alex Stone", "Writer", "Photo added manually", "/authors/btest/photo", "https://www.audible.co.uk/author/Alex-Stone/B001KD3HS8"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/authors/btest/photo", nil))
	if w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatal("missing author photo")
	}
}

type artworkHistory struct{ service.Artifacts }

func (artworkHistory) History(_ context.Context, _ service.Detail, run string) (service.Files, error) {
	return service.Files{Run: run, Record: history.Record{Covers: []string{"original.jpg"}}}, nil
}

func TestEarlierArtwork(t *testing.T) {
	d := data{Tab: "details", Detail: &service.Detail{Book: book.Book{ID: "test", Status: book.Imported}},
		Files: service.Files{Run: "edit", Runs: []history.Run{{ID: "edit"}, {ID: "original"}}}}
	d.loadArtwork(context.Background(), artworkHistory{})
	w := httptest.NewRecorder()
	d.Detail.Document = &book.Document{Details: &book.Details{Title: "Spin"}}
	render(w, d)
	if !strings.Contains(w.Body.String(), "covers/0?run=original") || d.Files.Run != "edit" {
		t.Fatal("expected earlier artwork without changing the selected run")
	}
}

func TestBookDetailsRows(t *testing.T) {
	w := httptest.NewRecorder()
	doc := &book.Document{Audio: &book.Audio{Duration: 11010.64}, Details: &book.Details{
		Subtitle: "A short guide",
		Audible:  &book.Audible{Store: "es", ASIN: "B09Q9WQ1QJ"},
		Credits: []book.Credit{
			{Role: "narrator", Name: "Sam Bell"},
			{Role: "author", Name: "Alex Stone"},
			{Role: "narrator", Name: "Jo Lee"},
		},
		Language: "en", Publisher: "Recorded Books", ReleaseDate: "2018-03-29",
		Cover: &book.Cover{Width: 2400, Height: 2400},
	}}
	render(w, data{Tab: "details", Detail: &service.Detail{Book: book.Book{ID: "test"}, Document: doc},
		Files: service.Files{Run: "saved", Record: history.Record{Covers: []string{"original.jpg", "edition.png"}}}})
	for _, path := range []string{"cover", "covers/0?run=saved", "covers/1?run=saved"} {
		if !strings.Contains(w.Body.String(), `<a data-cover href="/books/test/`+path+`"><img`) {
			t.Errorf("missing artwork preview for %s", path)
		}
	}
	if !strings.Contains(w.Body.String(), "Duration</dt><dd>3h 4m</dd>") || strings.Contains(w.Body.String(), "3h3m31s") {
		t.Fatal("expected rounded duration only in the details rows")
	}
	if !strings.Contains(w.Body.String(), "Subtitle</dt><dd>A short guide") ||
		strings.Count(w.Body.String(), "Narrators</dt>") != 1 ||
		!strings.Contains(w.Body.String(), "<li>Sam Bell</li><li>Jo Lee</li>") {
		t.Fatal("expected a labeled subtitle and one ordered narrator list")
	}
	for _, row := range []string{"https://www.audible.es/pd/B09Q9WQ1QJ", "Language</dt><dd>en", "Publisher</dt><dd>Recorded Books", "Release date</dt><dd>2018-03-29", "2400 × 2400 px"} {
		if !strings.Contains(w.Body.String(), row) {
			t.Errorf("missing details row %q", row)
		}
	}
}

func TestSavedRunSelection(t *testing.T) {
	w := httptest.NewRecorder()
	render(w, data{
		Tab: "files", Detail: &service.Detail{Book: book.Book{ID: "test", Status: book.Imported}},
		Files: service.Files{Run: "older", Runs: []history.Run{{ID: "newer"}, {ID: "older"}}},
	})
	body := w.Body.String()
	if !strings.Contains(body, "Saved runs") || !strings.Contains(body, `run=older" aria-current="page"`) || strings.Count(body, `aria-current="page"`) != 1 {
		t.Fatal("expected the selected run to be identified above the files")
	}
}

func TestDesignAssets(t *testing.T) {
	if strings.Contains(page, "API token") || strings.Contains(script, "Authorization") {
		t.Fatal("web review should not request credentials")
	}
	if !strings.Contains(page, `<dialog id="coverDialog"`) || !strings.Contains(page, `aria-label="Close cover"`) {
		t.Fatal("missing cover dialog or close button")
	}
	if !strings.Contains(script, `id="comparison" aria-live="polite"></section><section id="editionDetails"`) {
		t.Fatal("edition details should follow the comparison")
	}
	for _, group := range []string{"edition", "matchAction"} {
		if !strings.Contains(script, `type="radio" name="`+group+`"`) {
			t.Errorf("missing radio group %s", group)
		}
	}
	h := Handler(nil)
	for path, expected := range map[string]string{"/style.css": "--blue:", "/app.js": "comparisonResult", "/ui.js": "circle-check"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), expected) {
			t.Fatal(path, w.Code)
		}
	}
}

func TestChapterSettingsControl(t *testing.T) {
	if !strings.Contains(ui, "settings: '<path") || !strings.Contains(chapterScript, "icon('settings')") || !strings.Contains(chapterScript, "Chapter listening settings") {
		t.Fatal("missing chapter settings icon or accessible label")
	}
	if !strings.Contains(style, ".chapterSettings:hover") || !strings.Contains(style, ".chapterSettings:focus-visible") {
		t.Fatal("missing hover or keyboard tooltip")
	}
}

func TestChapterFileDropFeedback(t *testing.T) {
	for _, handler := range []string{"ondragover", "ondragleave", "ondrop"} {
		if !strings.Contains(chapterScript, "player."+handler) {
			t.Errorf("missing file drop handler %s", handler)
		}
	}
	if !strings.Contains(style, ".localPlayer.dragging") || !strings.Contains(chapterScript, "Drop to play this file") {
		t.Fatal("missing visible file drop feedback")
	}
}

func TestChapterPlaybackSource(t *testing.T) {
	if !strings.Contains(chapterScript, "icon('x')") || !strings.Contains(chapterScript, "Close local file and use server clips") || !strings.Contains(chapterScript, "Local file closed.") {
		t.Fatal("missing local playback exit or confirmation")
	}
}

func TestChapterNavigation(t *testing.T) {
	for _, control := range []string{"Previous chapter", "Next chapter", "Undo last edit", "Set start to playhead", "Feedback for chapter", "Listen from 3 seconds before the mark", "aria-current", "local.ontimeupdate", "scrollIntoView"} {
		if !strings.Contains(chapterScript, control) {
			t.Errorf("missing chapter navigation %s", control)
		}
	}
	if !strings.Contains(style, "tr[aria-current") {
		t.Fatal("missing active chapter highlight")
	}
}

func TestChapterRowControls(t *testing.T) {
	if !strings.Contains(chapterScript, `class="heard">'+icon('ear')`) || !strings.Contains(ui, "ear: '<path") {
		t.Fatal("use the ear icon for the transcript")
	}
	if strings.Contains(chapterScript, "player.querySelector('.undo')") || !strings.Contains(chapterScript, "row.querySelector('.undo')") {
		t.Fatal("undo belongs to the edited row")
	}
	if !strings.Contains(chapterScript, "note.hidden = true") || !strings.Contains(chapterScript, "aria-expanded") {
		t.Fatal("feedback should open on demand")
	}
}

func TestChapterPlayer(t *testing.T) {
	if !strings.Contains(chapterScript, "<audio controls hidden>") || !strings.Contains(chapterScript, "local.onpause") || !strings.Contains(chapterScript, "local.onplay") {
		t.Fatal("native playback should show precise time when paused")
	}
	for _, asset := range []string{script, chapterScript, page} {
		if strings.Contains(asset, "·") || strings.Contains(asset, " — ") {
			t.Fatal("unexpected separator")
		}
	}
}

func TestWebReadOnly(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(root + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service.NewLocal(&pipeline.Runner{Store: db, Root: root}, "me")
	path := t.TempDir() + "/<script>"
	os.Mkdir(path, 0777)
	b, err := s.Add(t.Context(), service.AddRequest{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(s)
	for _, c := range []struct {
		method, path string
		code         int
		contains     string
	}{{"GET", "/", 200, "&lt;script&gt;"}, {"GET", "/books/" + b.ID, 200, "&lt;script&gt;"}, {"GET", "/api/v1/books", 200, b.ID}, {"POST", "/", 405, ""}, {"HEAD", "/health", 200, ""}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, c.path, nil))
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.contains) || strings.Contains(w.Body.String(), "<script>") {
			t.Fatal(c, w.Code, w.Body.String())
		}
	}
}
func TestTransformProgress(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(root + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service.NewLocal(&pipeline.Runner{Store: db, Root: root}, "me")
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	b.Stage, b.Status = book.Transform, book.Running
	if err = db.UpdateBook(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	if err = db.SetProgress(t.Context(), b.ID, b.Stage, "track 7/45"); err != nil {
		t.Fatal(err)
	}
	if err = db.AddEvent(t.Context(), b.ID, journal.Event{Stage: book.Gather, Kind: "started", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err = db.SetProgress(t.Context(), b.ID, book.Gather, "checking 2 of 5 editions"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/books/" + b.ID} {
		w := httptest.NewRecorder()
		Handler(s).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if !strings.Contains(w.Body.String(), "track 7/45") || !strings.Contains(w.Body.String(), "checking 2 of 5 editions") || path == "/" && !strings.Contains(w.Body.String(), "Worker stopped") {
			t.Fatal(path, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	Handler(s).ServeHTTP(w, httptest.NewRequest("GET", "/books/"+b.ID+"/cover", nil))
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/") {
		t.Fatal(w.Code)
	}
}
func TestPipelineDetailsAvailability(t *testing.T) {
	for _, tc := range []struct {
		name    string
		doc     *book.Document
		summary string
	}{
		{"gather", &book.Document{Editions: []book.Edition{{Title: "Spin"}}}, ""},
		{"match", &book.Document{Details: &book.Details{Title: "Spin", Publisher: "Press"}}, "Book details"},
		{"chapters", &book.Document{Details: &book.Details{Title: "Spin"}, FinalChapters: &book.FinalChapters{List: []book.FinalChapter{{Chapter: book.Chapter{Title: "Opening"}}}}}, "Book details and chapters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			render(w, data{Tab: "pipeline", Selected: "gather", Detail: &service.Detail{Book: book.Book{ID: "test", Status: book.Running, Stage: book.Transform}, Document: tc.doc}})
			body := w.Body.String()
			if w.Code != 200 || strings.Contains(body, `<details class="full">`) != (tc.summary != "") || tc.summary != "" && !strings.Contains(body, `<summary class="link">`+tc.summary+`</summary>`) {
				t.Fatal("unexpected pipeline details", w.Code)
			}
		})
	}
}

func TestActivePage(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(root + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service.NewLocal(&pipeline.Runner{Store: db, Root: root}, "me")
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Cancel(t.Context(), b.ID); err != nil {
		t.Fatal(err)
	}
	h := Handler(s)
	for _, path := range []string{"/", "/?all=true", "/?active=true", "/review"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		body := w.Body.String()
		showHistory := path == "/" || path == "/?all=true"
		if !strings.Contains(body, "http-equiv=\"refresh\" content=\"10\"") || strings.Contains(body, b.ID) != showHistory || showHistory && !strings.Contains(body, "<h2>Cancelled</h2>") {
			t.Fatal(body)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/books/"+b.ID, nil))
	if !strings.Contains(w.Body.String(), "aria-current=\"step\"") || !strings.Contains(w.Body.String(), "Cancelled") {
		t.Fatal("expected a selected cancelled phase")
	}
}
func TestProposalPage(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(root + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service.NewLocal(&pipeline.Runner{Store: db, Root: root}, "me")
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 20, 20)))
	if err = s.SetCover(t.Context(), b.ID, img.Bytes()); err != nil {
		t.Fatal(err)
	}
	d, err := s.Show(t.Context(), b.ID)
	if err != nil {
		t.Fatal(err)
	}
	d.Document.Audio = &book.Audio{Duration: 3723.2841}
	d.Document.Details = &book.Details{Title: "Spin", Doubts: []string{"check the title"}, Cover: &book.Cover{File: d.Document.Corrections["cover"].Value, Width: 20, Height: 20}}
	d.Document.FinalChapters = &book.FinalChapters{List: []book.FinalChapter{{Chapter: book.Chapter{Title: "Opening"}}}}
	d.Document.Save(b.WorkDir + "/pipeline.json")
	if err := db.SaveStage(t.Context(), b, d.Document, "match", journal.Event{Stage: book.Match, Kind: "done", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	list := httptest.NewRecorder()
	Handler(s).ServeHTTP(list, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(list.Body.String(), ">Spin</a>") || strings.Contains(list.Body.String(), b.TitleGuess) {
		t.Fatal(list.Body.String())
	}
	h := Handler(s)
	path := "/books/" + b.ID
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	for _, want := range []string{"check the title", "<h1>Spin</h1>", "1h2m3s", "20 × 20 px", "Opening", path + "/cover", "Book pipeline", "Transform", "Chapters", "Publish", "Activity", "pipeline.json"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatal(want)
		}
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path+"/cover", nil))
	if w.Code != 200 || !bytes.Equal(img.Bytes(), w.Body.Bytes()) {
		t.Fatal(w.Code)
	}
}
