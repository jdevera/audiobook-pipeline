package book

import "strings"

type Difference struct {
	Source   string `json:"source"`
	Field    string `json:"field"`
	Expected any    `json:"expected"`
	Actual   any    `json:"actual"`
}

type LibraryDocument struct {
	Version       int           `json:"version"`
	ID            string        `json:"id"`
	Details       Details       `json:"details"`
	Audio         Audio         `json:"audio"`
	FinalChapters FinalChapters `json:"final_chapters"`
}

func (v Details) Problems() []string {
	var problems []string
	for _, field := range []struct{ label, value string }{
		{"title", v.Title}, {"sort title", v.SortTitle}, {"language", v.Language}, {"file_under", v.FileUnder},
	} {
		if strings.TrimSpace(field.value) == "" {
			problems = append(problems, "no "+field.label)
		}
	}
	for _, role := range []string{"author", "narrator"} {
		found := false
		for _, credit := range v.Credits {
			if credit.Role == role && strings.TrimSpace(credit.Name) != "" {
				found = true
				break
			}
		}
		if !found {
			problems = append(problems, "no "+role)
		}
	}
	return problems
}

func (v *FinalChapters) Problems(duration float64) []string {
	if v == nil || len(v.List) == 0 {
		return []string{"no chapters"}
	}
	var issues []string
	if v.List[0].Start != 0 {
		issues = append(issues, "chapters must start at 0")
	}
	for i, c := range v.List {
		if i > 0 && c.Start <= v.List[i-1].Start {
			issues = append(issues, "chapters must increase")
			break
		}
	}
	for _, c := range v.List {
		if c.Start < 0 || c.Start >= duration {
			issues = append(issues, "chapter outside the book")
			break
		}
	}
	return issues
}
