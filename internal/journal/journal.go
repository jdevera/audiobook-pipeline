package journal

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type Event struct {
	At                   time.Time
	Stage                book.Stage
	Kind, Message, Actor string
}

func (e Event) Line() string {
	msg := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(e.Message)
	return fmt.Sprintf("%s  %s %-11s%-11s%s", e.At.Local().Format("2006-01-02 15:04"), e.Stage.Number(), e.Stage.Label(), e.Kind, msg)
}
func Append(path string, e Event) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666) // #nosec G302 G306 -- The umask controls access to shared working files.
	if err != nil {
		return err
	}
	_, err = f.WriteString(e.Line() + "\n")
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
func LastLine(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	s := strings.TrimSuffix(string(data), "\n")
	return s[strings.LastIndexByte(s, '\n')+1:], nil
}
