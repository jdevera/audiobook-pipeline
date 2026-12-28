package service

import (
	"context"
	"encoding/json"

	"github.com/jdevera/audiobook-pipeline/internal/check"
	"github.com/jdevera/audiobook-pipeline/internal/embed"
	"github.com/jdevera/audiobook-pipeline/internal/publish"
)

func (l *local) Check(ctx context.Context, ref string, quick bool) (check.Report, error) {
	c := check.Checker{Store: l.r.Store}
	for _, stage := range l.r.Stages {
		switch s := stage.(type) {
		case interface{ LibraryRoot() string }:
			c.Root = s.LibraryRoot()
		case embed.Stage:
			c.Marks = s.Marks
		case publish.Stage:
			c.Servers = s.Servers
		case *publish.Stage:
			c.Servers = s.Servers
		}
	}
	if ref != "" {
		b, err := l.Resolve(ctx, ref)
		if err != nil {
			return check.Report{}, err
		}
		ref = b.ID
	}
	report, err := c.Run(ctx, ref, quick)
	if err == nil {
		raw, _ := json.Marshal(report)
		l.r.Store.RememberCheck(raw)
	}
	return report, translate(err, "internal")
}
func (l *local) LastCheck(ctx context.Context) (check.Report, error) {
	var report check.Report
	raw := l.r.Store.LastCheck()
	if len(raw) == 0 {
		return report, nil
	}
	return report, json.Unmarshal(raw, &report)
}
