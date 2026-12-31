package chapters

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type modelReply func(*http.Request) (*http.Response, error)

func (f modelReply) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestChapterAdvice(t *testing.T) {
	d := doc()
	d.Source.Path = "private-path"
	d.FinalChapters = &book.FinalChapters{List: []book.FinalChapter{{Chapter: book.Chapter{Title: "Opening"}, Heard: "Opening credits"}}}
	for _, tc := range []struct {
		list  string
		valid bool
	}{
		{"00:00:00.000 Opening\n00:00:04.000 Chapter 1", true},
		{"00:00:00.000 Opening\n00:02:00.000 Past end", false},
		{"00:00:01.000 Opening", false},
	} {
		advisor := Advisor{URL: "https://example.test/chat", Model: "test", client: &http.Client{Transport: modelReply(func(req *http.Request) (*http.Response, error) {
			data, err := io.ReadAll(req.Body)
			if err != nil || strings.Contains(string(data), "private-path") || !strings.Contains(string(data), "Opening credits") || !strings.Contains(string(data), "check the title") {
				t.Fatal(string(data), err)
			}
			content, _ := json.Marshal(Advice{List: tc.list, Explanation: "New chapter"})
			response, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}}}})
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(response)))}, nil
		})}}
		result, err := advisor.Suggest(t.Context(), d, Feedback{Notes: "check the title", Draft: "00:00:00.000 Opening"})
		if (err == nil) != tc.valid || tc.valid && result.List != tc.list+"\n" || len(d.FinalChapters.List) != 1 {
			t.Fatal(result, err)
		}
	}
}
