package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"

	"github.com/DocStyleOrg/bdown/internal/api"
)

// emailsEdit opens an email in the user's editor and saves the changes.
// Like update, it never schedules or publishes: front matter can't carry a send time.
func (a *App) emailsEdit(args []string) (err error) {
	fs := a.flags("emails edit", `bdown emails edit ID [--yes] [--json]

Opens the email as Markdown with front matter in $VISUAL or $EDITOR,
shows what changed and asks before saving. It never schedules or sends.
To clear a field, leave its value empty; deleting the line keeps it as is.`)
	yes := fs.Bool("yes", false, "save without asking for confirmation")
	asJSON := fs.Bool("json", false, "print raw JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 2 {
		return usagef("emails edit takes only an ID; to update from a file, run: bdown emails update ID FILE.md")
	}
	if err := exactArgs(pos, 1, "an email ID"); err != nil {
		return err
	}
	if !a.IsTTY() {
		return errors.New("emails edit needs a terminal; in scripts, use emails get --body and emails update")
	}

	id := pos[0]
	var orig api.Email
	if err := a.api().Do(a.ctx, api.Request{Method: "GET", Path: emailPath(id)}, &orig); err != nil {
		return err
	}
	text, err := formatDraft(orig)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp("", "bdown-*.md")
	if err != nil {
		return err
	}
	path := tmp.Name()
	_, werr := tmp.WriteString(text)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(path)
		return werr
	}

	// Keep the file whenever it holds edits that weren't saved, so no work is lost.
	saved, dirty := false, false
	defer func() {
		if !saved && dirty {
			hint := fmt.Sprintf("your edits are kept in %s\napply them with: bdown emails update %s %s", path, id, path)
			if err == nil {
				fmt.Fprintln(a.Err, hint)
			} else {
				err = fmt.Errorf("%w\n%s", err, hint)
			}
			return
		}
		_ = os.Remove(path)
	}()

	editErr := a.Edit(path)
	data, rerr := os.ReadFile(path)
	if rerr != nil {
		return rerr
	}
	dirty = string(data) != text
	if editErr != nil {
		return fmt.Errorf("%w; nothing was saved", editErr)
	}

	d, warnings, err := parseDraft(string(data))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, w := range warnings {
		fmt.Fprintf(a.Err, "warning: %s\n", w)
	}

	p, summary := draftChanges(orig, d)
	if len(p) == 0 {
		dirty = false
		fmt.Fprintln(a.Err, "No changes.")
		return nil
	}
	fmt.Fprintf(a.Err, "Changes to %s:\n", id)
	for _, s := range summary {
		fmt.Fprintf(a.Err, "  %s\n", s)
	}
	if err := a.confirm(*yes, fmt.Sprintf("Save changes to %q (%s)?", orig.Subject, orig.Status)); err != nil {
		return err
	}

	// Don't overwrite changes someone made elsewhere while the editor was open.
	var now api.Email
	if err := a.api().Do(a.ctx, api.Request{Method: "GET", Path: emailPath(id)}, &now); err != nil {
		return err
	}
	if changed, _ := draftChanges(orig, emailDraft(now)); len(changed) > 0 || normBody(now.Body) != normBody(orig.Body) {
		return fmt.Errorf("email %s changed on Buttondown while you were editing; nothing was saved", id)
	}

	var raw json.RawMessage
	if err := a.api().Do(a.ctx, api.Request{Method: "PATCH", Path: emailPath(id), Body: p}, &raw); err != nil {
		return err
	}
	saved = true
	if *asJSON {
		return a.printJSON(raw)
	}
	var e api.Email
	_ = json.Unmarshal(raw, &e)
	fmt.Fprintf(a.Out, "Updated %s\n", e.ID)
	a.printEmail(e)
	return nil
}

// draftFields are the front matter keys edit writes, in order.
var draftFields = []string{"subject", "description", "slug", "canonical_url"}

// editorModeRe matches the marker Buttondown puts at the top of a body to pin
// its format, e.g. "<!-- buttondown-editor-mode: plaintext -->", with the
// blank lines after it.
var editorModeRe = regexp.MustCompile(`\A[ \t]*<!--\s*buttondown-editor-mode:[^>]*-->[ \t]*(?:\r?\n)*`)

// splitEditorMode separates a leading editor-mode marker from the rest of the body.
func splitEditorMode(body string) (marker, rest string) {
	m := editorModeRe.FindString(body)
	return m, body[len(m):]
}

// emailDraft is what edit shows: the editor-mode marker is kept out of the
// file and put back on save (see draftChanges).
func emailDraft(e api.Email) Draft {
	_, body := splitEditorMode(e.Body)
	return Draft{
		Subject: e.Subject, Description: e.Description, Slug: e.Slug, CanonicalURL: e.CanonicalURL, Body: body,
		has: map[string]bool{"subject": true, "description": true, "slug": true, "canonical_url": true},
	}
}

func (d Draft) field(key string) string {
	switch key {
	case "subject":
		return d.Subject
	case "description":
		return d.Description
	case "slug":
		return d.Slug
	case "canonical_url":
		return d.CanonicalURL
	}
	return ""
}

// formatDraft renders an email in the format parseDraft reads.
func formatDraft(e api.Email) (string, error) {
	d := emailDraft(e)
	var b strings.Builder
	b.WriteString("---\n")
	for _, k := range draftFields {
		v := d.field(k)
		if strings.ContainsAny(v, "\r\n") {
			return "", fmt.Errorf("the %s has a line break, which front matter can't hold; change it with emails update --%s", k, strings.ReplaceAll(k, "_", "-"))
		}
		fmt.Fprintf(&b, "%s: %s\n", k, fmQuote(v))
	}
	b.WriteString("---\n\n")
	b.WriteString(d.Body)
	if !strings.HasSuffix(d.Body, "\n") {
		b.WriteString("\n")
	}
	return b.String(), nil
}

// fmQuote quotes a value only when parseDraft would otherwise change it.
func fmQuote(v string) string {
	wrapped := len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'')
	if v != strings.TrimSpace(v) || wrapped {
		return `"` + strings.ReplaceAll(v, `"`, `\"`) + `"`
	}
	return v
}

// draftChanges returns the PATCH payload for fields that differ, and a summary line for each.
// Fields missing from the edited front matter are left alone.
func draftChanges(orig api.Email, d Draft) (map[string]any, []string) {
	o := emailDraft(orig)
	p := map[string]any{}
	var summary []string
	for _, k := range draftFields {
		if !d.has[k] || d.field(k) == o.field(k) {
			continue
		}
		p[k] = d.field(k)
		summary = append(summary, fmt.Sprintf("%s: %q → %q", k, truncate(o.field(k), 60), truncate(d.field(k), 60)))
	}
	if normBody(d.Body) != normBody(o.Body) {
		body := d.Body
		// Restore Buttondown's format marker unless the edit brings its own.
		if marker, _ := splitEditorMode(orig.Body); marker != "" {
			if own, _ := splitEditorMode(body); own == "" {
				body = marker + body
			}
		}
		p["body"] = body
		summary = append(summary, fmt.Sprintf("body: %d → %d lines", lineCount(o.Body), lineCount(d.Body)))
	}
	return p, summary
}

// normBody ignores differences editors introduce: line endings and surrounding blank lines.
func normBody(s string) string {
	return strings.Trim(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

func lineCount(s string) int {
	s = normBody(s)
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// runEditor opens path in $VISUAL, $EDITOR or a platform default, on the real terminal.
// It deliberately doesn't use the context: Ctrl-C belongs to the editor.
func (a *App) runEditor(path string) error {
	ed := strings.TrimSpace(a.Getenv("VISUAL"))
	if ed == "" {
		ed = strings.TrimSpace(a.Getenv("EDITOR"))
	}
	if ed == "" {
		ed = "vi"
		if runtime.GOOS == "windows" {
			ed = "notepad"
		}
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		f := strings.Fields(ed)
		cmd = exec.Command(f[0], append(f[1:], path)...)
	} else {
		// Like git: let the shell split "code --wait" and expand ~.
		cmd = exec.Command("sh", "-c", ed+` "$@"`, ed, path)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = a.In, a.Out, a.Err
	// Wrappers such as `op run` pipe stdout and stderr through a filter. A
	// full-screen editor drawing into that pipe garbles the terminal, so give
	// it the controlling terminal itself when there is one.
	if tty, err := openTTY(); err == nil {
		defer func() { _ = tty.Close() }()
		cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("editor %q: %w", ed, err)
	}
	return nil
}

// openTTY opens the controlling terminal. It fails on Windows and without one.
func openTTY() (*os.File, error) {
	if runtime.GOOS == "windows" {
		return nil, errors.New("no /dev/tty on windows")
	}
	return os.OpenFile("/dev/tty", os.O_RDWR, 0)
}
