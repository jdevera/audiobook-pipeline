package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

type display struct {
	color bool
	width int
}

func terminalDisplay(out io.Writer) display {
	f, ok := out.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return display{}
	}
	width, _, _ := term.GetSize(int(f.Fd()))
	return display{color: os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb", width: width}
}

func (d display) style(code, text string) string {
	if !d.color {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (d display) heading(text string) string { return d.style("1", text) }
func (d display) key(text string) string     { return d.style("1;36", text) }
func (d display) warning(text string) string { return d.style("1;33", text) }
func (d display) success(text string) string { return d.style("32", text) }

func (d display) bookRow(out io.Writer, row service.StatusItem, log bool) error {
	label := strings.ReplaceAll(string(row.State), "_", " ")
	switch row.State {
	case book.NeedsApproval, book.Paused:
		label = d.warning(strings.ToUpper(label))
	case book.Imported, book.Finished:
		label = d.success(label)
	}
	if row.Stage != "" {
		label += " · " + row.Stage
	}
	if _, err := fmt.Fprintf(out, "%s  %s  %s\n", d.heading(row.ID), row.Title, label); err != nil {
		return err
	}
	if row.Progress != "" {
		if _, err := fmt.Fprintln(out, "  "+strings.ReplaceAll(row.Progress, "\n", "\n  ")); err != nil {
			return err
		}
	}
	if log && row.LastLine != "" {
		_, err := fmt.Fprintln(out, "  "+row.LastLine)
		return err
	}
	return nil
}
