package book

type Credit struct {
	Name string `json:"name"`
	Role string `json:"role"`
	ASIN string `json:"asin,omitempty"`
}
type Series struct {
	Name     string `json:"name"`
	Position string `json:"position"`
}
type EditionChapters struct {
	Seconds  float64   `json:"seconds,omitempty"`
	Accurate bool      `json:"accurate"`
	List     []Chapter `json:"list"`
}
type Edition struct {
	CompanionPDF bool            `json:"companion_pdf,omitempty"`
	ASIN         string          `json:"asin"`
	Store        string          `json:"store"`
	FoundBy      string          `json:"found_by"`
	Title        string          `json:"title"`
	Subtitle     string          `json:"subtitle"`
	Credits      []Credit        `json:"credits"`
	Series       []Series        `json:"series"`
	Language     string          `json:"language"`
	Publisher    string          `json:"publisher"`
	ReleaseDate  string          `json:"release_date"`
	Description  string          `json:"description"`
	Genres       []string        `json:"genres"`
	Tags         []string        `json:"tags"`
	Minutes      int             `json:"minutes"`
	Abridged     bool            `json:"abridged"`
	Cover        *Cover          `json:"cover"`
	Chapters     EditionChapters `json:"chapters"`
	ImageURL     string          `json:"-"`
}

func (d *Document) HasEdition(value string) bool {
	for _, e := range d.Editions {
		if value == e.ASIN+":"+e.Store {
			return true
		}
	}
	return false
}

func (d *Document) Proposal(number int) *Details {
	if number < 1 || number > len(d.Proposals) || number > len(d.Editions) {
		return nil
	}
	v := d.Proposals[number-1]
	e := d.Editions[number-1]
	if v == nil || v.Audible == nil || v.Audible.ASIN != e.ASIN || v.Audible.Store != e.Store {
		return nil
	}
	return v
}

type Correction struct {
	Value string `json:"value"`
	By    string `json:"by"`
}
type Audible struct {
	ASIN  string `json:"asin"`
	Store string `json:"store"`
}
type Details struct {
	Audible      *Audible `json:"audible"`
	Title        string   `json:"title"`
	Subtitle     string   `json:"subtitle"`
	SortTitle    string   `json:"sort_title"`
	Series       []Series `json:"series"`
	Credits      []Credit `json:"credits"`
	FileUnder    string   `json:"file_under"`
	Language     string   `json:"language"`
	Publisher    string   `json:"publisher"`
	ReleaseDate  string   `json:"release_date"`
	OriginalYear int      `json:"original_year"`
	Description  string   `json:"description"`
	Genres       []string `json:"genres"`
	Tags         []string `json:"tags"`
	Abridged     bool     `json:"abridged"`
	Cover        *Cover   `json:"cover"`
	Doubts       []string `json:"doubts"`
}
