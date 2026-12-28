package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestFormula(t *testing.T) {
	var checksums []string
	for i, platform := range []string{"darwin-arm64", "linux-arm64", "linux-amd64"} {
		checksums = append(checksums, fmt.Sprintf("%064x  abp-%s.tar.gz", i, platform))
	}
	got, err := formula("v1.2.3", strings.Join(checksums, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "darwin-amd64") || !strings.Contains(got, "depends_on arch: :arm64") {
		t.Error("macOS must require Apple silicon")
	}
	for i, line := range checksums {
		hash, file, _ := strings.Cut(line, "  ")
		if !strings.Contains(got, "/v1.2.3/"+file+"\"\n      sha256 \""+hash+"\"") {
			t.Errorf("missing archive or checksum for %s", file)
		}
		if _, err := formula("v1.2.3", strings.Join(append(checksums[:i:i], checksums[i+1:]...), "\n")); err == nil {
			t.Errorf("accepted missing %s", file)
		}
	}
}
