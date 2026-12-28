package transform

import (
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/media"
)

func TestProgress(t *testing.T) {
	start := time.Unix(100, 0)
	var messages []string
	p := progress{start: start, tracks: 45, total: 3600, report: func(msg string) { messages = append(messages, msg) }}
	for i := 0; i <= 30; i++ {
		p.update(start.Add(time.Duration(i)*time.Second), media.Progress{Track: 2, Seconds: float64(i * 30)})
	}
	if len(messages) != 7 || !strings.Contains(messages[6], "track 2/45") || !strings.Contains(messages[6], "00:15:00 / 01:00:00") || !strings.Contains(messages[6], "25%") || !strings.Contains(messages[6], "30s elapsed") || !strings.Contains(messages[6], "about 1m30s left") {
		t.Fatal(messages)
	}
	if strings.Contains(messages[1], "left") {
		t.Fatal("premature estimate")
	}
	p.update(start.Add(31*time.Second), media.Progress{Track: 45, Seconds: 3601, Finalizing: true})
	if !strings.Contains(messages[7], "finalizing") || strings.Contains(messages[7], "left") {
		t.Fatal(messages)
	}
}
