package media

import (
	"math"
	"os/exec"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
)

func TestOnset(t *testing.T) {
	path := t.TempDir() + "/pauses.wav"
	args := []string{"-v", "error", "-f", "lavfi", "-i", "sine=d=2", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono:d=0.5", "-filter_complex", "[0:a][1:a][0:a][1:a][0:a]concat=n=5:v=0:a=1", path}
	if b, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	for _, at := range []float64{2.5, 5} {
		got, found, err := (Tools{}).Onset(t.Context(), path, at-.1)
		if err != nil || !found || math.Abs(got-at) > .06 {
			t.Fatal(at, got, found, err)
		}
	}
	if _, found, err := (Tools{}).Onset(t.Context(), path, 0); err != nil || found {
		t.Fatal(found, err)
	}
	p := mediatest.Tone(t, t.TempDir(), "tone.wav", mediatest.ToneOpts{Seconds: 12})
	if _, found, err := (Tools{}).Onset(t.Context(), p, 5); err != nil || found {
		t.Fatal(found, err)
	}
}
