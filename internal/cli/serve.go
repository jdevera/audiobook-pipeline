package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/api"
	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/inbox"
	"github.com/jdevera/audiobook-pipeline/internal/intake"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/service"
	"github.com/jdevera/audiobook-pipeline/internal/web"
)

type settings struct {
	poll, quiet   time.Duration
	listen, pause string
}

func serveSettings() (settings, error) {
	cfg := settings{listen: setting("LISTEN", "127.0.0.1:8080"), pause: setting("PAUSE_AFTER", "")}
	var err error
	cfg.poll, err = time.ParseDuration(setting("INBOX_POLL", "5s"))
	if err != nil {
		return cfg, err
	}
	cfg.quiet, err = time.ParseDuration(setting("INBOX_QUIET", "10s"))
	if err != nil {
		return cfg, err
	}
	return cfg, cfg.validate()
}
func (c settings) validate() error {
	if c.poll <= 0 || c.quiet <= 0 {
		return errors.New("inbox times must be positive")
	}
	return nil
}
func serve(s service.Service, r *pipeline.Runner, source *intake.Stage) *cobra.Command {
	cfg, err := serveSettings()
	cmd := &cobra.Command{Use: "serve", Short: "Watch the inbox and serve book status", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		if err != nil {
			return err
		}
		checkChapterModel(cmd.Context(), r, cmd.ErrOrStderr())
		return cfg.run(cmd.Context(), s, r, source.Unfinished)
	}}
	workerLimit(cmd, r)
	flags := cmd.Flags()
	flags.DurationVar(&cfg.poll, "inbox-poll", cfg.poll, "time between inbox checks")
	flags.DurationVar(&cfg.quiet, "inbox-quiet", cfg.quiet, "time without changes before taking a book")
	flags.StringVar(&cfg.listen, "listen", cfg.listen, "status page address")
	flags.StringVar(&cfg.pause, "pause-after", cfg.pause, "pause inbox books after this stage")
	return cmd
}
func (c settings) run(ctx context.Context, s service.Service, r *pipeline.Runner, unfinished intake.Endings) error {
	if err := c.validate(); err != nil {
		return err
	}
	var pause book.Stage
	if c.pause != "" {
		n, err := book.ParseStage(c.pause)
		if err != nil {
			return err
		}
		pause = n
	}
	dir := filepath.Join(r.Root, "inbox")
	if err := os.MkdirAll(dir, 0777); err != nil {
		return err
	} // #nosec G301 -- The umask controls the shared inbox.
	box := inbox.Inbox{Dir: dir, Quiet: c.quiet, Unfinished: unfinished, Take: func(ctx context.Context, path string) error {
		_, err := r.Add(ctx, path, true, pause, r.Actor)
		return err
	}}
	handler := api.NewServer(func(actor string) service.Service { return service.NewLocal(r, actor) })
	server := &http.Server{Addr: c.listen, Handler: web.WithAPI(s, handler), ReadHeaderTimeout: 5 * time.Second}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.Wake = make(chan struct{}, 1)
	results := make(chan error, 3)
	go func() { results <- r.Work(ctx, false) }()
	go func() { results <- server.ListenAndServe() }()
	go func() {
		ticker := time.NewTicker(c.poll)
		defer ticker.Stop()
		for {
			if err := box.Scan(ctx); err != nil {
				results <- err
				return
			}
			select {
			case <-ctx.Done():
				results <- ctx.Err()
				return
			case <-ticker.C:
			}
		}
	}()
	err := <-results
	cancel()
	stop, finish := context.WithTimeout(context.Background(), 5*time.Second)
	defer finish()
	shutdown := server.Shutdown(stop)
	for range 2 {
		other := <-results
		if err == nil || errors.Is(err, context.Canceled) {
			if !errors.Is(other, http.ErrServerClosed) {
				err = other
			}
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, http.ErrServerClosed) {
		return shutdown
	}
	return errors.Join(fmt.Errorf("serve: %w", err), shutdown)
}

func chapterAdvisor() chapters.Advisor {
	return chapters.Advisor{URL: setting("CHAPTER_MODEL_URL", ""), Model: setting("CHAPTER_MODEL", ""), KeyFile: setting("CHAPTER_MODEL_KEY_FILE", "")}
}

func modelCheck() *cobra.Command {
	var live bool
	cmd := &cobra.Command{Use: "check", Short: "Check the local chapter model settings without inference", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		a := chapterAdvisor()
		message, err := a.Check(cmd.Context())
		if err != nil {
			return err
		}
		if _, err = fmt.Fprintln(cmd.OutOrStdout(), message); err != nil {
			return err
		}
		if !live {
			return nil
		}
		if err = a.TestSuggestion(cmd.Context()); err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "The model returned a valid chapter list for a sample book.")
		return err
	}}
	cmd.Flags().BoolVar(&live, "live", false, "request a sample suggestion, which may incur a charge")
	return cmd
}

func checkChapterModel(ctx context.Context, r *pipeline.Runner, out io.Writer) {
	for i, stage := range r.Stages {
		s, ok := stage.(chapters.Stage)
		if !ok {
			continue
		}
		if s.Advisor == (chapters.Advisor{}) {
			_, _ = fmt.Fprintln(out, "AI chapter suggestions disabled: no model configured.")
			return
		}
		message, err := s.Advisor.Check(ctx)
		if err != nil {
			_, _ = fmt.Fprintf(out, "AI chapter suggestions disabled: %v. Restart abp serve after correcting the settings.\n", err)
			s.Advisor = chapters.Advisor{}
			r.Stages[i] = s
			return
		}
		_, _ = fmt.Fprintf(out, "AI chapter suggestions enabled: %s.\n", message)
		return
	}
}
