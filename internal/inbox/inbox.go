package inbox

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/intake"
)

type Inbox struct {
	Unfinished intake.Endings
	Dir        string
	Quiet      time.Duration
	Now        func() time.Time
	Take       func(context.Context, string) error
	seen       map[string]observation
	failures   map[string]string
}
type observation struct {
	signature string
	since     time.Time
	taken     bool
}

func (i *Inbox) Scan(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	files, err := os.ReadDir(i.Dir)
	if err != nil {
		i.report(i.Dir, err)
		return nil
	}
	delete(i.failures, i.Dir)
	now := time.Now()
	if i.Now != nil {
		now = i.Now()
	}
	next := map[string]observation{}
	for _, file := range files {
		if err = ctx.Err(); err != nil {
			return err
		}
		name := file.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			continue
		}
		path := filepath.Join(i.Dir, name)
		signature, ready, err := i.Unfinished.Inspect(path)
		if err != nil {
			if !os.IsNotExist(err) {
				i.report(path, err)
			}
			continue
		}
		if !ready {
			delete(i.failures, path)
			continue
		}
		prev, ok := i.seen[name]
		if !ok || prev.signature != signature {
			next[name] = observation{signature: signature, since: now}
			continue
		}
		if !prev.taken && now.Sub(prev.since) >= i.Quiet {
			if err = i.Take(ctx, path); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				i.report(path, err)
				next[name] = prev
				continue
			}
			delete(i.failures, path)
			prev.taken = true
		}
		next[name] = prev
	}
	for path := range i.failures {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			delete(i.failures, path)
		}
	}
	i.seen = next
	return nil
}
func (i *Inbox) report(path string, err error) {
	if i.failures == nil {
		i.failures = map[string]string{}
	}
	if i.failures[path] != err.Error() {
		log.Printf("inbox %s: %v", path, err)
		i.failures[path] = err.Error()
	}
}
