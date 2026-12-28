package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"strings"
)

func formula(tag, sums string) (string, error) {
	if !regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(tag) {
		return "", fmt.Errorf("invalid release tag %q", tag)
	}
	hashes := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(sums), "\n") {
		hash, file, _ := strings.Cut(line, "  ")
		hashes[file] = hash
	}
	var out strings.Builder
	fmt.Fprintf(&out, `class Abp < Formula
  desc "Convert and manage audiobooks with abp"
  homepage "https://github.com/jdevera/audiobook-pipeline"
  version "%s"
  license "MIT"

`, tag[1:])
	for _, system := range []string{"macos", "linux"} {
		target := system
		if system == "macos" {
			target = "darwin"
			out.WriteString("  on_macos do\n    depends_on arch: :arm64\n  end\n\n")
		}
		fmt.Fprintf(&out, "  on_%s do\n", system)
		for _, arch := range []string{"arm64", "amd64"} {
			if target == "darwin" && arch == "amd64" {
				continue
			}
			file := "abp-" + target + "-" + arch + ".tar.gz"
			if !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(hashes[file]) {
				return "", fmt.Errorf("missing or invalid checksum for %s", file)
			}
			if arch == "arm64" {
				out.WriteString("    if Hardware::CPU.arm?\n")
			} else {
				out.WriteString("    elsif Hardware::CPU.intel?\n")
			}
			fmt.Fprintf(&out, `      url "https://github.com/jdevera/audiobook-pipeline/releases/download/%s/%s"
      sha256 "%s"
`, tag, file, hashes[file])
		}
		out.WriteString("    end\n  end\n\n")
	}
	out.WriteString(`  def install
    bin.install "abp"
  end

  test do
    system bin/"abp", "context", "ls"
  end
end
`)
	return out.String(), nil
}

func main() {
	sums, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	result, err := formula(os.Getenv("GITHUB_REF_NAME"), string(sums))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(result)
}
