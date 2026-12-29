package book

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
