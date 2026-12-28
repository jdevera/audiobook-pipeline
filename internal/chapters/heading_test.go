package chapters

import "testing"

func TestHeadings(t *testing.T) {
	for _, tc := range []struct {
		title, heard string
		word         int
	}{
		{"002 2: The Tree of Knowledge", "to its unique language. two. THE TREE OF KONLEGE", 4},
		{"005 Part Two: The Agricultural Revolution", "PART two THE AGRICULTURAL REVELULUUN FIV HISTORY'S BIGGEST FROUD", 0},
		{"11: Imperial Visions", "Of steel. Eleven. Imperial Visions", 2},
		{"Chapter 2", "Attitudes. If you want to sum up Canada", -1},
		{"01 - Chapter 1 - The Texan", "1. The Texan. It was love at first sight.", 0},
		{"029.1. Rotos y divididos", "Uno. Rotos y divididos.", 0},
		{"11. Captain Black", "Captain Black brightened immediately", 0},
		{"11. Captain Black", "Eleven alone", -1},
		{"Capítulo 3", "Capítulo tres", 0},
		{"Chapter 21", "Chapter twenty-one", 0},
	} {
		h := ParseHeading(tc.title)
		score, word := Hear(tc.heard, h)
		if (score >= .6) != (tc.word >= 0) || tc.word >= 0 && word != tc.word {
			t.Errorf("%+v: %v at %d", h, score, word)
		}
	}
	if h := ParseHeading("Part 2 - Chapter 1"); h.Number != 1 || h.Text != "" {
		t.Fatal(h)
	}
	for _, title := range []string{"Opening credits", "End Credits", "Epigraph", "Dedicatoria", "Créditos finales", "Chapter 3 (continuación)", "The Texan Continued"} {
		if !ParseHeading(title).Silent {
			t.Error(title)
		}
	}
}

func TestRealHeadings(t *testing.T) {
	for _, pair := range [][2]string{{"Book Conclusion", "Book conclusion. My favorite professor"}, {"Chapter 7 - McWatt", "seven Macquat Ordinarily"}, {"Chapter Six Contiinued", "Chapter six continued"}} {
		score, word := Hear(pair[1], ParseHeading(pair[0]))
		if word != 0 || score < .6 {
			t.Errorf("%v: %v at %d", pair, score, word)
		}
	}
}

func TestRomanHeadings(t *testing.T) {
	for _, tc := range []struct {
		title, heard string
		number       int
	}{
		{"II - Egalité", "Part two Egalité", 2},
		{"III. X", "Three X", 3},
		{"Part IV: X", "Part four X", 4},
		{"Chapter IX", "Chapter nine", 9},
		{"I - Liberty", "Part One, Liberté, Chapter One", 1},
		{"I am here", "", 0},
		{"The X factor", "", 0},
		{"III X", "", 0},
		{"IC. Wrong", "", 0},
	} {
		h := ParseHeading(tc.title)
		if h.Number != tc.number {
			t.Errorf("%s: %+v", tc.title, h)
		}
		if tc.heard != "" {
			score, word := Hear(tc.heard, h)
			if word != 0 || score < .6 {
				t.Errorf("%s: %v at %d", tc.title, score, word)
			}
		}
	}
}

func TestInterludesAndChaplain(t *testing.T) {
	for _, tc := range []struct {
		title, heard string
		number       int
	}{
		{"I-3. El ritmo de lo perdido", "Primero 3. El ritmo de lo perdido", 3},
		{"I.1. Puuli", "Primero uno. Puli", 1},
		{"I-13. Rysn", "Primero 13. Raisen", 13},
		{"I-4. Kaza", "Primero 4. Caza", 4},
		{"I-2. Ellista", "Primero 2. Elista", 2},
		{"I-5. Taravangian", "Primero cinco. Tarabangian", 5},
		{"I-6. Esta es mía", "Primero seis. Esta es mía", 6},
		{"I-7. Emisaria", "Primero 7. Emisaria", 7},
		{"I-8. Mem", "Primero 8. Mem", 8},
		{"I-9. Tu verdadero trabajo", "Primero 9. Tu verdadero trabajo", 9},
		{"I-10. Sheler", "Primero diez. Scheller", 10},
		{"I-11. Su recompensa", "Primero 11. Su recompensa", 11},
		{"I-12. El ritmo de la retir", "Primero 12. El ritmo de la retirada", 12},
		{"I-14. Teft", "Primero 14. Teft", 14},
		{"Chapter 25 - The Chaplain", "25. THE CHAPLEN It was already some time since the chaplain had first begun wondering what", 25},
	} {
		h := ParseHeading(tc.title)
		score, word, numbered := hear(tc.heard, h)
		if h.Number != tc.number || score < .6 || word != 0 || !numbered {
			t.Errorf("%s: %+v, %v at %d, numbered %v", tc.title, h, score, word, numbered)
		}
	}
}
