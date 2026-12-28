// Command markdown checks that each prose paragraph fits on one source line.
package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

var (
	block = regexp.MustCompile(`^(#{1,6}(\s|$)|>|---$|\*\*\*$)`)
	list  = regexp.MustCompile(`^([-+*]|[0-9]+[.)])\s`)
	table = regexp.MustCompile(`^\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)+\|?$`)
)

func main() {
	root, err := os.OpenRoot(".")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	failed := false
	for _, path := range os.Args[1:] {
		data, err := root.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			failed = true
			continue
		}
		for _, line := range wrapped(string(data)) {
			fmt.Fprintf(os.Stderr, "%s:%d: keep the paragraph on one line\n", path, line)
			failed = true
		}
	}
	if err := root.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		failed = true
	}
	if failed {
		os.Exit(1)
	}
}

func wrapped(text string) []int {
	var lines []int
	var fence string
	var prose, inList, inTable bool
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if fence != "" {
			if strings.HasPrefix(line, fence) && strings.Trim(line, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if i == 0 && line == "---" {
			fence = "---"
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:len(line)-len(strings.TrimLeft(line, line[:1]))]
			prose = false
			continue
		}
		if line == "" || block.MatchString(line) {
			prose, inList, inTable = false, false, false
			continue
		}
		inList = list.MatchString(line) || inList && raw != strings.TrimLeft(raw, " \t")
		inTable = table.MatchString(line) || inTable && strings.Contains(line, "|")
		if inList || inTable || strings.HasPrefix(raw, "    ") || strings.HasPrefix(raw, "\t") {
			prose = false
			continue
		}
		if prose {
			lines = append(lines, i+1)
		}
		prose = true
	}
	return lines
}
