package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/glamour/v2"
	"github.com/charmbracelet/x/ansi"
)

const maxRenderWidth = 100

// outTerm reports whether Out is a terminal, and its width.
func (a *App) outTerm() (int, bool) {
	if a.OutTerm == nil {
		return 0, false
	}
	return a.OutTerm()
}

// renderMarkdown formats Markdown for the terminal. Without color (or with
// NO_COLOR set) it still lays the text out, using plain characters only.
// GLAMOUR_STYLE picks a built-in style (dark, light, dracula, ...) or a JSON style file.
func (a *App) renderMarkdown(md string, color bool) (string, error) {
	style := "notty"
	if color && a.Getenv("NO_COLOR") == "" {
		style = strings.TrimSpace(a.Getenv("GLAMOUR_STYLE"))
		if style == "" {
			style = "dark"
		}
	}
	width := 80
	if w, ok := a.outTerm(); ok && w > 0 {
		width = min(w, maxRenderWidth)
	}
	r, err := glamour.NewTermRenderer(glamour.WithStylePath(style), glamour.WithWordWrap(width))
	if err != nil {
		return "", fmt.Errorf("GLAMOUR_STYLE %q: %w", style, err)
	}
	out, err := r.Render(md)
	if err != nil || style != "notty" {
		return out, err
	}
	// Even the plain style emits OSC 8 hyperlinks and pads lines; keep pipes clean.
	lines := strings.Split(ansi.Strip(out), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n"), nil
}

func (a *App) emailsPreview(args []string) error {
	fs := a.flags("emails preview", `bdown emails preview FILE.md|-

Renders a local Markdown file, with its front matter, the way emails get shows
an email. Nothing is sent to Buttondown.`)
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := exactArgs(pos, 1, "FILE.md (or - for stdin)"); err != nil {
		return err
	}
	var data []byte
	if pos[0] == "-" {
		data, err = io.ReadAll(a.In)
	} else {
		data, err = os.ReadFile(pos[0])
	}
	if err != nil {
		return err
	}
	d, warnings, err := parseDraft(string(data))
	if err != nil {
		return fmt.Errorf("%s: %w", pos[0], err)
	}
	for _, w := range warnings {
		fmt.Fprintf(a.Err, "warning: %s: %s\n", pos[0], w)
	}
	for _, f := range []struct{ label, key, val string }{
		{"Subject:     ", "subject", d.Subject},
		{"Description: ", "description", d.Description},
		{"Slug:        ", "slug", d.Slug},
		{"Canonical:   ", "canonical_url", d.CanonicalURL},
	} {
		if d.has[f.key] && f.val != "" {
			fmt.Fprintf(a.Out, "%s%s\n", f.label, f.val)
		}
	}
	_, color := a.outTerm()
	out, err := a.renderMarkdown(d.Body, color)
	if err != nil {
		return err
	}
	_, err = io.WriteString(a.Out, out)
	return err
}
