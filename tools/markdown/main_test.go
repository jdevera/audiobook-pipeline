package main

import (
	"slices"
	"testing"
)

func TestWrapped(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []int
	}{
		{"One paragraph.\n\nAnother one.", nil},
		{"One paragraph\ncontinued here.", []int{2}},
		{"# Heading\nParagraph.\n- One\n- Two\n1. First\n2. Second", nil},
		{"| A | B |\n| --- | --- |\n| C | D |", nil},
		{"A | B\n--- | ---\nC | D", nil},
		{"- First item\n  continued here\n  and here\n- Second item", nil},
		{"---\nname: test\ndescription: example\n---\nOne\nTwo", []int{6}},
		{"```go\nline one\nline two\n```\nOne\nTwo", []int{6}},
		{"~~~~\n~~~\nline one\nline two\n~~~~", nil},
		{"    line one\n    line two", nil},
	} {
		if got := wrapped(tc.text); !slices.Equal(got, tc.want) {
			t.Errorf("%q: got %v, want %v", tc.text, got, tc.want)
		}
	}
}
