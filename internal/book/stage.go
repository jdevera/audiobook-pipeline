package book

import (
	"fmt"
	"strings"
)

type Stage int

const (
	Intake Stage = 10 * (iota + 1)
	Transform
	Gather
	Match
	ChaptersStage
	Ready
	Embed
	Import
	Publish
)

var names = map[Stage]string{Intake: "Intake", Transform: "Transform", Gather: "Gather", Match: "Match", ChaptersStage: "Chapters", Ready: "Ready check", Embed: "Embed", Import: "Import", Publish: "Publish"}

func (s Stage) Number() string { return fmt.Sprintf("%03d", s) }
func (s Stage) Label() string {
	if s == Ready {
		return "READY"
	}
	return strings.ToUpper(names[s])
}
func ParseStage(s string) (Stage, error) {
	for n, name := range names {
		if s == n.Number() || s == fmt.Sprint(int(n)) || strings.EqualFold(s, name) || strings.EqualFold(s, n.Label()) {
			return n, nil
		}
	}
	return 0, fmt.Errorf("unknown stage %q", s)
}
