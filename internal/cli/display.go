package cli

import (
	"io"
	"os"

	"golang.org/x/term"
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
