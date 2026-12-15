package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/DocStyleOrg/bdown/internal/api"
)

const editEmail = `{"id":"em_1","status":"draft","subject":"Hello","description":"Preview","slug":"hello","canonical_url":"","body":"# Hi\n\nBody text."}`

func editReply(c call) (int, string) {
	if c.Method == "PATCH" {
		return 200, `{"id":"em_1","status":"draft","subject":"Hello again"}`
	}
	return 200, editEmail
}

// rewrite returns a fake editor that applies replacements to the file and records its path.
func rewrite(t *testing.T, path *string, pairs ...string) func(string) error {
	return func(p string) error {
		*path = p
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := string(data)
		for i := 0; i < len(pairs); i += 2 {
			if !strings.Contains(s, pairs[i]) {
				t.Fatalf("editor: %q not in file:\n%s", pairs[i], s)
			}
			s = strings.Replace(s, pairs[i], pairs[i+1], 1)
		}
		return os.WriteFile(p, []byte(s), 0o600)
	}
}

func TestEditSavesOnlyChangedFields(t *testing.T) {
	f := &fake{reply: editReply}
	var path string
	edit := rewrite(t, &path, "subject: Hello\n", "subject: Hello again\n", "Body text.", "Body text.\n\nMore.")
	code, out, errOut := runEdit(t, f, "y\n", true, edit, "emails", "edit", "em_1")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	c := f.last("PATCH")
	if c == nil || c.Path != "/v1/emails/em_1" {
		t.Fatalf("PATCH: %+v", c)
	}
	if len(c.Body) != 2 || c.Body["subject"] != "Hello again" || c.Body["body"] != "# Hi\n\nBody text.\n\nMore.\n" {
		t.Errorf("payload %v", c.Body)
	}
	if !strings.Contains(errOut, `subject: "Hello" → "Hello again"`) || !strings.Contains(errOut, "body: 3 → 5 lines") {
		t.Errorf("summary: %s", errOut)
	}
	if !strings.Contains(out, "Updated em_1") {
		t.Errorf("out: %s", out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("temp file not removed: %v", err)
	}
}

func TestEditNoChanges(t *testing.T) {
	f := &fake{reply: editReply}
	var path string
	code, _, errOut := runEdit(t, f, "", true, rewrite(t, &path), "emails", "edit", "em_1")
	if code != 0 || !strings.Contains(errOut, "No changes.") {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if f.last("PATCH") != nil {
		t.Fatal("must not PATCH without changes")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("temp file not removed: %v", err)
	}
}

func TestEditDeclinedKeepsFile(t *testing.T) {
	f := &fake{reply: editReply}
	var path string
	edit := rewrite(t, &path, "Body text.", "Changed.")
	code, _, errOut := runEdit(t, f, "n\n", true, edit, "emails", "edit", "em_1")
	if code != 1 || !strings.Contains(errOut, "aborted") {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if f.last("PATCH") != nil {
		t.Fatal("must not PATCH when declined")
	}
	if !strings.Contains(errOut, "bdown emails update em_1 "+path) {
		t.Errorf("missing recovery hint: %s", errOut)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "Changed.") {
		t.Fatalf("edits not kept: %v %q", err, data)
	}
	_ = os.Remove(path)
}

func TestEditRefusesWhenChangedRemotely(t *testing.T) {
	gets := 0
	f := &fake{reply: func(c call) (int, string) {
		if c.Method == "GET" {
			gets++
			if gets > 1 {
				return 200, strings.Replace(editEmail, "Body text.", "Edited in the browser.", 1)
			}
		}
		return editReply(c)
	}}
	var path string
	edit := rewrite(t, &path, "Body text.", "Changed.")
	code, _, errOut := runEdit(t, f, "", true, edit, "emails", "edit", "em_1", "--yes")
	if code != 1 || !strings.Contains(errOut, "changed on Buttondown") {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if f.last("PATCH") != nil {
		t.Fatal("must not PATCH over remote changes")
	}
	_ = os.Remove(path)
}

func TestEditEditorFailsWithoutChanges(t *testing.T) {
	f := &fake{reply: editReply}
	var path string
	edit := func(p string) error { path = p; return os.ErrInvalid }
	code, _, errOut := runEdit(t, f, "", true, edit, "emails", "edit", "em_1")
	if code != 1 || !strings.Contains(errOut, "nothing was saved") || strings.Contains(errOut, "kept in") {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("temp file not removed: %v", err)
	}
}

func TestEditUsage(t *testing.T) {
	f := &fake{reply: editReply}
	if code, _, errOut := run(t, f, "", true, "emails", "edit", "em_1", "post.md"); code != 2 || !strings.Contains(errOut, "emails update ID FILE.md") {
		t.Errorf("two args: code %d: %s", code, errOut)
	}
	if code, _, errOut := run(t, f, "", false, "emails", "edit", "em_1"); code != 1 || !strings.Contains(errOut, "needs a terminal") {
		t.Errorf("no tty: code %d: %s", code, errOut)
	}
	if len(f.calls) != 0 {
		t.Errorf("unexpected API calls: %v", f.calls)
	}
}

func TestFormatDraftRoundTrip(t *testing.T) {
	e := api.Email{
		Subject:      `"Quoted" title`,
		Description:  "  padded  ",
		Slug:         "a: b # not a comment",
		CanonicalURL: `'x'`,
		Body:         "---\nnot front matter\n",
	}
	text, err := formatDraft(e)
	if err != nil {
		t.Fatal(err)
	}
	d, warnings, err := parseDraft(text)
	if err != nil || len(warnings) > 0 {
		t.Fatalf("%v %v\n%s", err, warnings, text)
	}
	if p, _ := draftChanges(e, d); len(p) != 0 {
		t.Errorf("round trip changed %v\n%s", p, text)
	}

	if _, err := formatDraft(api.Email{Description: "two\nlines"}); err == nil || !strings.Contains(err.Error(), "--description") {
		t.Errorf("line break: %v", err)
	}
}

func TestRunEditorUsesShellLikeGit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	path := filepath.Join(t.TempDir(), "with space.md")
	if err := os.WriteFile(path, []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env := map[string]string{"EDITOR": `sh -c 'echo b >> "$1"' editor`}
	a := &App{In: strings.NewReader(""), Out: &out, Err: &out, Getenv: func(k string) string { return env[k] }}
	if err := a.runEditor(path); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	if data, _ := os.ReadFile(path); string(data) != "a\nb\n" {
		t.Errorf("file = %q", data)
	}

	env["VISUAL"] = "false"
	if err := a.runEditor(path); err == nil || !strings.Contains(err.Error(), `editor "false"`) {
		t.Errorf("VISUAL should win and its failure be reported: %v", err)
	}
}

func TestEditKeepsEditorModeMarkerOutOfFile(t *testing.T) {
	const email = `{"id":"em_1","status":"draft","subject":"Hello","body":"<!-- buttondown-editor-mode: plaintext -->\n\nBody text."}`
	f := &fake{reply: func(c call) (int, string) {
		if c.Method == "PATCH" {
			return 200, `{"id":"em_1"}`
		}
		return 200, email
	}}
	var path string
	edit := func(p string) error {
		data, _ := os.ReadFile(p)
		if strings.Contains(string(data), "buttondown-editor-mode") {
			t.Errorf("marker shown in editor:\n%s", data)
		}
		return rewrite(t, &path, "Body text.", "New text.")(p)
	}
	code, _, errOut := runEdit(t, f, "", true, edit, "emails", "edit", "em_1", "--yes")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if got := f.last("PATCH").Body["body"]; got != "<!-- buttondown-editor-mode: plaintext -->\n\nNew text.\n" {
		t.Errorf("body = %q", got)
	}

	// An edit that brings its own marker keeps it, without doubling up.
	edit = rewrite(t, &path, "Body text.", "New text.", "---\n\n", "---\n\n<!-- buttondown-editor-mode: fancy -->\n")
	if code, _, errOut := runEdit(t, f, "", true, edit, "emails", "edit", "em_1", "--yes"); code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if got := f.last("PATCH").Body["body"]; got != "<!-- buttondown-editor-mode: fancy -->\nNew text.\n" {
		t.Errorf("own marker: body = %q", got)
	}
}
