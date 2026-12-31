package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
)

func TestServeDisablesInvalidChapterModel(t *testing.T) {
	r := &pipeline.Runner{Stages: []pipeline.Stage{chapters.Stage{Advisor: chapters.Advisor{
		URL: "https://example.test/v1/chat/completions", Model: "test", KeyFile: t.TempDir() + "/missing",
	}}}}
	var output strings.Builder
	checkChapterModel(t.Context(), r, &output)
	if r.Stages[0].(chapters.Stage).Advisor.Enabled() || !strings.Contains(output.String(), "disabled") || !strings.Contains(output.String(), "key") {
		t.Fatal(output.String())
	}
}

func TestInboxDefaults(t *testing.T) {
	t.Setenv("ABP_INBOX_QUIET", "")
	t.Setenv("ABP_INBOX_POLL", "")
	cfg, err := serveSettings()
	if err != nil || cfg.quiet != 10*time.Second || cfg.poll != 5*time.Second {
		t.Fatal(cfg, err)
	}
}

func TestSettings(t *testing.T) {
	t.Setenv("ABP_INBOX_QUIET", "2s")
	t.Setenv("ABP_INBOX_POLL", "1s")
	cfg, err := serveSettings()
	if err != nil || cfg.quiet != 2*time.Second || cfg.poll != time.Second {
		t.Fatal(cfg, err)
	}
	for _, value := range []string{"0s", "abc"} {
		t.Setenv("ABP_INBOX_POLL", value)
		if _, err = serveSettings(); err == nil {
			t.Fatal(value)
		}
	}
}
