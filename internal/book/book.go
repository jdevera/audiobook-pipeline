package book

import (
	"crypto/rand"
	"encoding/base32"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Status string

const (
	Queued        Status = "queued"
	Running       Status = "running"
	Cancelling    Status = "cancelling"
	NeedsApproval Status = "needs_you"
	Paused        Status = "paused"
	Failed        Status = "failed"
	Finished      Status = "done"
	Imported      Status = "imported"
	Changing      Status = "changing"
	Replaced      Status = "replaced"
	Cancelled     Status = "cancelled"
	CheckedOut    Status = "checked_out"
)

type Book struct {
	ID, TitleGuess, WorkDir string
	Status                  Status
	Stage, PauseAfter       Stage
	CreatedAt, UpdatedAt    time.Time
}

func NewID() string {
	var data [5]byte
	rand.Read(data[:])
	return "b" + strings.ToLower(base32.StdEncoding.EncodeToString(data[:])[:7])
}
func FolderName(id, titleGuess string) string {
	s := id + " - " + strings.Map(func(r rune) rune {
		if r == '/' || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, titleGuess)
	if len(s) > 100 {
		s = s[:100]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	return s
}
