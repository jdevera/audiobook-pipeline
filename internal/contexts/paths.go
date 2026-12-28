package contexts

import (
	"fmt"
	"path/filepath"
	"strings"
)

func (c Context) MapPath(typed, cwd string) (string, error) {
	relative := !filepath.IsAbs(typed)
	path := typed
	if relative {
		path = filepath.Join(cwd, typed)
	}
	if c.Name == "local" {
		return filepath.Clean(path), nil
	}
	var best Mapping
	for _, m := range c.Paths {
		here := filepath.Clean(m.Here)
		if len(here) > len(best.Here) && (path == here || strings.HasPrefix(path, strings.TrimSuffix(here, "/")+"/")) {
			best = Mapping{here, m.There}
		}
	}
	if best.Here != "" {
		return filepath.Join(best.There, strings.TrimPrefix(path, best.Here)), nil
	}
	if relative {
		return "", fmt.Errorf("no path mapping for %s", path)
	}
	return typed, nil
}
