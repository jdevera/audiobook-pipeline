package service

import (
	"context"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type StatusItem struct {
	ID       string      `json:"id"`
	Title    string      `json:"title"`
	State    book.Status `json:"state"`
	Stage    string      `json:"stage"`
	LastLine string      `json:"last_line"`
	Progress string      `json:"progress,omitempty"`
	Next     string      `json:"next,omitempty"`
}

type Status struct {
	Context   string       `json:"context,omitempty"`
	Worker    bool         `json:"worker"`
	Automatic []StatusItem `json:"automatic"`
	NeedsYou  []StatusItem `json:"needs_you"`
	Completed []StatusItem `json:"completed"`
	Stopped   []StatusItem `json:"stopped"`
}

func Overview(ctx context.Context, s Service) (Status, error) {
	books, err := s.List(ctx, false)
	if err != nil {
		return Status{}, err
	}
	active, err := s.WorkerActive(ctx)
	if err != nil {
		return Status{}, err
	}
	return GroupStatus(books, active), nil
}

func (item Summary) StatusItem() StatusItem {
	b := item.Book
	stage := b.Stage.Label()
	if len(item.Live) > 1 {
		stage = "TRANSFORM + GATHER"
	}
	return StatusItem{ID: b.ID, Title: item.Title, State: b.Status, Stage: stage, LastLine: item.LastLine, Progress: item.Progress}
}

func GroupStatus(books []Summary, active bool) Status {
	v := Status{Worker: active, Automatic: []StatusItem{}, NeedsYou: []StatusItem{}, Stopped: []StatusItem{}, Completed: []StatusItem{}}
	for _, item := range books {
		b := item.Book
		row := item.StatusItem()
		switch b.Status {
		case book.Finished:
			v.Completed = append(v.Completed, row)
		case book.NeedsApproval:
			row.Next = "abp review " + b.ID
			v.NeedsYou = append(v.NeedsYou, row)
		case book.Running, book.Queued, book.Changing, book.Cancelling:
			if active {
				v.Automatic = append(v.Automatic, row)
				continue
			}
			row.Next = "abp work"
			v.Stopped = append(v.Stopped, row)
		case book.Paused:
			row.Next = "abp resume " + b.ID
			v.Stopped = append(v.Stopped, row)
		case book.Failed:
			row.Next = "abp show " + b.ID
			v.Stopped = append(v.Stopped, row)
		case book.CheckedOut:
			row.Next = "Return the edited copy with abp checkin"
			v.Stopped = append(v.Stopped, row)
		}
	}
	return v
}
