package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/contexts"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

type waitingService struct {
	service.Service
	states []book.Status
}

func (s *waitingService) Resolve(_ context.Context, id string) (book.Book, error) {
	b := book.Book{ID: id, Status: s.states[0], Stage: book.ChaptersStage}
	s.states = s.states[1:]
	return b, nil
}
func (s *waitingService) Show(_ context.Context, id string) (service.Detail, error) {
	return service.Detail{Book: book.Book{ID: id, Status: book.NeedsApproval, Stage: book.Publish}}, nil
}
func TestWaitForNextQuestion(t *testing.T) {
	s := &selected{target: contexts.Context{Name: "remote"}, Service: &waitingService{states: []book.Status{book.Queued, book.Running, book.NeedsApproval}}}
	var out strings.Builder
	d, err := updated(t.Context(), s, nil, "b1", &out)
	if err != nil || d.Book.Status != book.NeedsApproval || d.Book.Stage != book.Publish || !strings.Contains(out.String(), "running") {
		t.Fatal(d, err, out.String())
	}
}
