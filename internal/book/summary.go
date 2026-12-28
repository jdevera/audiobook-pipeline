package book

import (
	"fmt"
	"path/filepath"
	"strings"
)

func FileCount(files []SourceFile) string {
	kind := strings.ToUpper(strings.TrimPrefix(filepath.Ext(files[0].Path), "."))
	for _, file := range files {
		if kind == "" || !strings.EqualFold(filepath.Ext(file.Path), "."+kind) {
			kind = "file"
			break
		}
	}
	if len(files) > 1 {
		kind += "s"
	}
	return fmt.Sprintf("%d %s", len(files), kind)
}

func Duration(seconds float64) string {
	if seconds < 3600 {
		return fmt.Sprintf("%.1f min", seconds/60)
	}
	return fmt.Sprintf("%.1f h", seconds/3600)
}
