package book

type LibraryDocument struct {
	Version       int           `json:"version"`
	ID            string        `json:"id"`
	Details       Details       `json:"details"`
	Audio         Audio         `json:"audio"`
	FinalChapters FinalChapters `json:"final_chapters"`
}
