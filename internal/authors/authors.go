package authors

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/audible"
	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

type Manager struct {
	Store       *store.Store
	Client      *audible.Client
	Credentials *book.Credentials
}

func (m *Manager) Find(ctx context.Context, name string) (book.Author, error) {
	return m.find(ctx, name, "")
}

func (m *Manager) find(ctx context.Context, name, id string) (book.Author, error) {
	list, err := m.Store.Authors(ctx)
	if err != nil {
		return book.Author{}, err
	}
	return Match(list, name, id)
}

// Match resolves an author by Audible ID or an unambiguous name or alias.
func Match(list []book.Author, name, id string) (book.Author, error) {
	var matches []book.Author
	for _, a := range list {
		if id == "" && name == a.ID || id != "" && id == a.ASIN {
			return a, nil
		}
		if strings.EqualFold(name, a.Name) || slices.ContainsFunc(a.OtherNames, func(other string) bool { return strings.EqualFold(other, name) }) {
			matches = append(matches, a)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return book.Author{}, fmt.Errorf("ambiguous author %q", name)
	}
	return book.Author{}, store.ErrNotFound
}

func fullness(a audible.Author) int {
	points := 0
	if a.Description != "" {
		points++
	}
	if a.Image != "" {
		points++
	}
	return points
}

// A name search may return the same profile several times. Only use a
// credential-insensitive match when it identifies a single profile.
func (m *Manager) candidates(ctx context.Context, a *book.Author) ([]string, error) {
	name := m.Credentials.LookupName(a.Name)
	for _, query := range []string{a.Name, name} {
		results, err := m.Client.SearchAuthors(ctx, a.Store, query)
		if err != nil {
			return nil, err
		}
		var ids []string
		for _, candidate := range results {
			if candidate.ASIN == "" || candidate.ASIN == a.ASIN || slices.Contains(ids, candidate.ASIN) {
				continue
			}
			if strings.EqualFold(candidate.Name, a.Name) || a.ASIN == "" && strings.EqualFold(m.Credentials.LookupName(candidate.Name), name) {
				ids = append(ids, candidate.ASIN)
			}
		}
		if a.ASIN == "" && len(ids) > 1 {
			return nil, nil
		}
		if len(ids) > 0 || query == name || a.ASIN != "" {
			return ids, nil
		}
	}
	return nil, nil
}

func (m *Manager) fetch(ctx context.Context, a *book.Author) error {
	if m.Client == nil || (a.Corrected["bio"] || a.Bio != "") && (a.Corrected["photo"] || len(a.Photo) > 0) {
		return nil
	}
	var best audible.Author
	var err error
	if a.ASIN != "" {
		best, err = m.Client.Author(ctx, a.Store, a.ASIN)
		if err != nil {
			return err
		}
	}
	if fullness(best) < 2 {
		candidates, err := m.candidates(ctx, a)
		if err != nil {
			return err
		}
		for _, id := range candidates {
			v, err := m.Client.Author(ctx, a.Store, id)
			if err != nil {
				return err
			}
			if v.ASIN == id && strings.EqualFold(m.Credentials.LookupName(v.Name), m.Credentials.LookupName(a.Name)) && fullness(v) > fullness(best) {
				best = v
			}
			if fullness(best) == 2 {
				break
			}
		}
	}
	if !a.Corrected["asin"] && best.ASIN != "" {
		a.ASIN = best.ASIN
	}
	if !a.Corrected["bio"] && best.Description != "" {
		a.Bio = best.Description
	}
	if !a.Corrected["photo"] && best.Image != "" && len(a.Photo) == 0 {
		raw, ok, err := m.Client.Cover(ctx, best.Image)
		if err != nil {
			return err
		}
		if ok {
			return photo(a, raw)
		}
	}
	return nil
}

func photo(a *book.Author, raw []byte) error {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		return err
	}
	a.Photo = buf.Bytes()
	a.PhotoFile = "author.jpg"
	return nil
}

func checksum(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func (m *Manager) write(ctx context.Context, a *book.Author, dir string) error {
	data, err := json.MarshalIndent(struct {
		Version    int      `json:"version"`
		Name       string   `json:"name"`
		OtherNames []string `json:"other_names"`
		ASIN       string   `json:"asin"`
		Bio        string   `json:"bio"`
	}{1, a.Name, a.OtherNames, a.ASIN, a.Bio}, "", "  ")
	if err != nil {
		return err
	}
	files := map[string][]byte{"author.json": append(data, '\n')}
	if len(a.Photo) > 0 {
		files["author.jpg"] = a.Photo
	}
	for name, raw := range files {
		path := filepath.Join(dir, name)
		old, err := os.ReadFile(path)
		if err == nil && a.Written[path] != checksum(old) {
			return fmt.Errorf("author file changed: %s", path)
		}
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if bytes.Equal(old, raw) {
			continue
		}
		if err = book.WriteFile(path, raw); err != nil {
			return err
		}
		a.Written[path] = checksum(raw)
	}
	return m.Store.SaveAuthor(ctx, *a)
}

func (m *Manager) Record(ctx context.Context, dir string, d *book.Details) error {
	id, region := "", "us"
	if d.Audible != nil && d.Audible.Store != "" {
		region = d.Audible.Store
	}
	for _, credit := range d.Credits {
		if credit.Role == "author" && credit.Name == d.FileUnder {
			id = credit.ASIN
			break
		}
	}
	a, err := m.find(ctx, d.FileUnder, id)
	if errors.Is(err, store.ErrNotFound) {
		a = book.Author{ID: book.NewID(), Name: d.FileUnder, ASIN: id, Store: region, Corrected: map[string]bool{}, Written: map[string]string{}, OtherNames: []string{}}
	} else if err != nil {
		return err
	}
	err = m.fetch(ctx, &a)
	if saveErr := m.Store.SaveAuthor(ctx, a); saveErr != nil {
		return saveErr
	}
	return errors.Join(err, m.write(ctx, &a, dir))
}

func (m *Manager) Set(ctx context.Context, name, field, value string, raw []byte) error {
	a, err := m.Find(ctx, name)
	if err != nil {
		return err
	}
	switch field {
	case "name":
		if strings.TrimSpace(value) == "" {
			return errors.New("empty author name")
		}
		a.OtherNames = append(a.OtherNames, a.Name)
		a.Name = value
	case "bio":
		a.Bio = value
	case "asin":
		a.ASIN = value
	case "other_names":
		a.OtherNames = []string{}
		for _, v := range strings.Split(value, ";") {
			if v = strings.TrimSpace(v); v != "" {
				a.OtherNames = append(a.OtherNames, v)
			}
		}
	case "photo":
		if err = photo(&a, raw); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown author field %q", field)
	}
	a.Corrected[field] = true
	var folders []string
	for path := range a.Written {
		if filepath.Base(path) == "author.json" {
			folders = append(folders, filepath.Dir(path))
		}
	}
	for _, folder := range folders {
		if err = m.write(ctx, &a, folder); err != nil {
			return err
		}
	}
	return m.Store.SaveAuthor(ctx, a)
}
