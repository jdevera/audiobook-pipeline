package gather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/audible"
	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/match"
	"github.com/jdevera/audiobook-pipeline/internal/media"
)

type Stage struct {
	Client *audible.Client
	Stores []string
}

func (Stage) Number() book.Stage { return book.Gather }
func (s Stage) Inputs(d *book.Document) string {
	edition := d.Corrections["edition"].Value
	if edition == "none" || d.HasEdition(edition) {
		edition = ""
		for _, e := range d.Editions {
			if e.FoundBy == "asked" {
				edition = e.ASIN + ":" + e.Store
				break
			}
		}
	}
	b, _ := json.Marshal(struct {
		Rules          int
		Title          string
		Tags           book.Clues
		Duration       float64
		Stores         []string
		Edition, Query string
	}{12, d.TitleGuess, d.Source.Tags, duration(d), s.Stores, edition, d.Corrections["query"].Value})
	return string(b)
}

func duration(d *book.Document) float64 {
	var total float64
	for _, file := range d.Source.Files {
		if file.Ignored == "" {
			total += file.Duration
		}
	}
	return total
}

var bracket = regexp.MustCompile(`(?i)\s*(?:\[[^]]+\]|\((?:unabridged|abridged|audiobook|mp3|m4b|m4a|[^)]*(?:book|volume|vol\.?|part|libro|series)\s*\d+[^)]*)\)|\.(?:mp3|m4b|m4a)$)`)

var separator = regexp.MustCompile(` - |: |\. |, [0-9]+\. `)

func queries(d *book.Document) ([]string, string) {
	name, author := d.TitleGuess, d.Source.Tags.Author
	var titles []string
	add := func(title string) {
		title = book.TitleClue(bracket.ReplaceAllString(title, ""))
		if title != "" && !slices.Contains(titles, title) {
			titles = append(titles, title)
		}
	}
	if q, a, ok := d.Query(); ok {
		add(q)
		author = a
	} else {
		if a, t, ok := strings.Cut(name, " - "); ok && (author == "" || match.SameAuthor(a, author)) {
			name = t
			if author == "" {
				author = book.AuthorNames(a)
			}
		}
		add(d.Source.Tags.Title)
		add(name)
	}
	for _, title := range titles {
		parts := separator.Split(title, -1)
		add(parts[len(parts)-1])
	}
	for _, title := range titles {
		add(match.MainTitle(title))
	}
	return titles, strings.TrimSpace(author)
}
func (s Stage) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	return s.RunWithProgress(ctx, dir, d, approved, note, nil)
}

func (s Stage) RunWithProgress(ctx context.Context, dir string, d *book.Document, approved bool, note, live func(string)) (book.Result, error) {
	client := s.Client
	if client == nil {
		client = &audible.Client{}
	}
	clues := d.Source.Tags
	stores := s.Stores
	if stores == nil {
		stores = []string{"us", "uk", "es"}
	}
	if clues.Store != "" {
		stores = append([]string{clues.Store}, stores...)
	}
	if strings.EqualFold(clues.Language, "es") && slices.Contains(stores, "es") {
		stores = append([]string{"es"}, stores...)
	}
	var ordered []string
	for _, store := range stores {
		if !audible.ValidStore(store) {
			return book.Result{}, fmt.Errorf("unknown store %q", store)
		}
		if !slices.Contains(ordered, store) {
			ordered = append(ordered, store)
		}
	}
	var editions []book.Edition
	seen := map[string]bool{}
	add := func(e book.Edition, by string) {
		key := e.Store + ":" + e.ASIN
		if seen[key] {
			return
		}
		seen[key] = true
		e.FoundBy = by
		editions = append(editions, e)
	}
	lookup := func(id, store, by string) error {
		if seen[store+":"+id] {
			return nil
		}
		e, ok, err := client.Product(ctx, store, id)
		if err != nil {
			return err
		}
		if ok {
			add(e, by)
		}
		return nil
	}
	if asked := d.Corrections["edition"].Value; asked != "" && asked != "none" {
		id, store, ok := strings.Cut(asked, ":")
		if !ok || !audible.ValidStore(store) {
			return book.Result{}, fmt.Errorf("invalid edition %q", asked)
		}
		if err := lookup(id, store, "asked"); err != nil {
			return book.Result{}, err
		}
	}
	if clues.ASIN != "" {
		by := "tag"
		if strings.Contains(filepath.Base(d.Source.Path), "["+clues.ASIN+"]") {
			by = "name"
		}
		for _, store := range ordered {
			if clues.Store != "" && store != clues.Store {
				continue
			}
			if err := lookup(clues.ASIN, store, by); err != nil {
				return book.Result{}, err
			}
		}
	}
	titles, author := queries(d)
	if note != nil && len(titles) != 0 {
		note(fmt.Sprintf("searching Audible for %q in %s", titles[0], strings.Join(ordered, ", ")))
	}
	for _, store := range ordered {
		var items []book.Edition
		if live != nil {
			live(fmt.Sprintf("searching Audible %s · %d editions found", store, len(editions)))
		}
		for _, by := range []string{author, ""} {
			for _, name := range titles {
				var err error
				items, err = client.Search(ctx, store, name, by)
				if err != nil {
					return book.Result{}, err
				}
				if len(items) > 0 {
					break
				}
			}
			if len(items) > 0 || by == "" {
				break
			}
		}
		for _, item := range items {
			add(item, "search")
		}
	}
	order := ranked(d, editions)
	var ignored = map[int]bool{}
	searches := 0
	for _, i := range order {
		if editions[i].FoundBy == "search" && searches >= 5 {
			continue
		}
		if live != nil {
			live(fmt.Sprintf("checking edition %s · %d found", editions[i].ASIN, len(editions)))
		}
		err := client.Enrich(ctx, &editions[i])
		if errors.Is(err, audible.ErrNotBook) {
			ignored[i] = true
			continue
		}
		if err != nil {
			return book.Result{}, err
		}
		if editions[i].FoundBy == "search" {
			searches++
		}
	}
	if live != nil {
		live("downloading covers")
	}
	count, err := covers(ctx, client, dir, editions, order, ignored, note)
	if err != nil {
		return book.Result{}, err
	}
	d.Editions = nil
	for i, e := range editions {
		if !ignored[i] {
			d.Editions = append(d.Editions, e)
		}
	}
	message := "nothing found"
	if len(d.Editions) > 0 {
		message = fmt.Sprintf("%d editions, %d covers", len(d.Editions), count)
	}
	return book.Result{Outcome: book.Done, Message: message}, nil
}
func ranked(d *book.Document, editions []book.Edition) []int {
	source := *d
	source.Audio = &book.Audio{Duration: duration(d)}
	var order []int
	for i := range editions {
		order = append(order, i)
	}
	rank := func(e book.Edition) int {
		points, _ := match.Score(&source, e)
		if e.FoundBy == "asked" {
			return 100
		}
		if e.FoundBy != "search" {
			return points + 20
		}
		return points
	}
	slices.SortStableFunc(order, func(i, j int) int { return rank(editions[j]) - rank(editions[i]) })
	return order
}
func covers(ctx context.Context, client *audible.Client, dir string, editions []book.Edition, order []int, ignored map[int]bool, note func(string)) (int, error) {
	count, attempts := 0, 0
	for _, i := range order {
		e := &editions[i]
		if ignored[i] || e.ImageURL == "" {
			continue
		}
		if attempts == 5 {
			break
		}
		attempts++
		data, ok, err := client.Cover(ctx, e.ImageURL)
		if err != nil {
			return 0, err
		}
		if !ok {
			if note != nil {
				note("missing cover: " + e.ASIN)
			}
			continue
		}
		img, w, h, ext, err := media.RepairImage(data)
		if err != nil {
			if note != nil {
				note("damaged cover: " + e.ASIN)
			}
			continue
		}
		folder := filepath.Join(dir, "gathered", "covers")
		if err = os.MkdirAll(folder, 0777); err != nil {
			return 0, err
		} // #nosec G301 -- The umask controls shared folders.
		name := fmt.Sprintf("gathered/covers/edition-%s-%s%s", e.Store, e.ASIN, ext)
		if !filepath.IsLocal(name) || strings.ContainsAny(e.ASIN, "/\\") {
			return 0, fmt.Errorf("invalid ASIN %q", e.ASIN)
		}
		if err = book.WriteFile(filepath.Join(dir, name), img); err != nil {
			return 0, err
		}
		e.Cover = &book.Cover{File: name, From: e.ImageURL, Width: w, Height: h}
		count++
	}
	return count, nil
}
