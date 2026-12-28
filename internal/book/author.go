package book

type Author struct {
	ID, Name, ASIN, Store, Bio, PhotoFile string
	OtherNames                            []string
	Corrected                             map[string]bool
	Photo                                 []byte            `json:"-"`
	Written                               map[string]string `json:"-"`
}
