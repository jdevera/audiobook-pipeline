package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishTap(t *testing.T) {
	dir := t.TempDir()
	mock := `gh() {
case "$*" in
  "api repos/jdevera/homebrew-tap/contents?ref=main --jq "*)
    echo "$EXISTING_SHA" ;;
  "api --method PUT repos/jdevera/homebrew-tap/contents/abp.rb "*)
    printf '%s\n' "$@" > "$REQUEST" ;;
  *) exit 1 ;;
esac
}
source ../publish-tap.sh
`
	if err := os.WriteFile(filepath.Join(dir, "abp.rb"), []byte("formula"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, sha := range []string{"", "oldsha"} {
		request := filepath.Join(dir, "request")
		cmd := exec.Command("/bin/bash", "-c", mock)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "RUNNER_TEMP=" + dir,
			"GH_TOKEN=test", "GITHUB_REF_NAME=v1.2.3", "EXISTING_SHA=" + sha, "REQUEST=" + request}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		data, err := os.ReadFile(request)
		if err != nil {
			t.Fatal(err)
		}
		got := string(data)
		if !strings.Contains(got, "content=Zm9ybXVsYQ==") || !strings.Contains(got, "branch=main") ||
			strings.Contains(got, "sha=") != (sha != "") || !strings.Contains(got, sha) {
			t.Errorf("unexpected request: %s", got)
		}
	}
}
