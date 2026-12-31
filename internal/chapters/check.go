package chapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

// Check only reads the provider's model catalog. Some compatible services
// expose chat completions without a catalog.
func (a Advisor) Check(ctx context.Context) (string, error) {
	if strings.TrimSpace(a.URL) == "" {
		return "", errors.New("set ABP_CHAPTER_MODEL_URL")
	}
	if strings.TrimSpace(a.Model) == "" {
		return "", errors.New("set ABP_CHAPTER_MODEL")
	}
	u, err := url.Parse(a.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errors.New("invalid ABP_CHAPTER_MODEL_URL")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	base, ok := strings.CutSuffix(strings.TrimSuffix(u.Path, "/"), "/chat/completions")
	if !ok {
		if _, err := a.key(); err != nil {
			return "", err
		}
		return "custom endpoint, model unverified", nil
	}
	u.Path = base + "/models"
	res, err := a.request(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return "provider has no model list, model unverified", nil
	case http.StatusOK:
	default:
		return "", fmt.Errorf("model list returned HTTP %d", res.StatusCode)
	}
	var models struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		HasMore bool `json:"has_more"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&models) != nil || models.Data == nil {
		return "could not read model list, model unverified", nil
	}
	for _, model := range models.Data {
		if model.ID == a.Model {
			return fmt.Sprintf("model %q listed", a.Model), nil
		}
	}
	if models.HasMore {
		return "partial model list, model unverified", nil
	}
	return "", fmt.Errorf("model %q not listed by provider", a.Model)
}

func (a Advisor) TestSuggestion(ctx context.Context) error {
	d := &book.Document{Audio: &book.Audio{Duration: 30}, FinalChapters: &book.FinalChapters{List: []book.FinalChapter{
		{Chapter: book.Chapter{Title: "Opening"}}, {Chapter: book.Chapter{Title: "Track 2", Start: 10}, Heard: "Chapter one"},
	}}}
	_, err := a.Suggest(ctx, d, Feedback{Draft: "00:00:00.000 Opening\n00:00:10.000 Track 2", Notes: "Use the spoken chapter number."})
	return err
}
