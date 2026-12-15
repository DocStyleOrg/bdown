package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const renderEmail = `{"id":"em_1","status":"draft","subject":"Hello","body":"# Hi\n\nSome **bold** text and a [link](https://example.com)."}`

func TestGetRendersBodyOnTerminal(t *testing.T) {
	f := &fake{reply: func(call) (int, string) { return 200, renderEmail }}
	code, out, errOut := runOpts(t, f, "", true, opts{outTerm: true}, "emails", "get", "em_1")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if !strings.Contains(out, "Subject:     Hello") || !strings.Contains(out, "\x1b[") || strings.Contains(out, "**bold**") {
		t.Errorf("not rendered:\n%q", out)
	}
}

func TestGetRawAndPipedKeepMarkdown(t *testing.T) {
	f := &fake{reply: func(call) (int, string) { return 200, renderEmail }}
	for name, o := range map[string]struct {
		opts opts
		args []string
	}{
		"raw":  {opts{outTerm: true}, []string{"--raw"}},
		"pipe": {opts{}, nil},
		"body": {opts{outTerm: true}, []string{"--body"}},
		"json": {opts{outTerm: true}, []string{"--json"}},
	} {
		code, out, errOut := runOpts(t, f, "", true, o.opts, append([]string{"emails", "get", "em_1"}, o.args...)...)
		if code != 0 {
			t.Fatalf("%s: code %d: %s", name, code, errOut)
		}
		if strings.Contains(out, "\x1b") || !strings.Contains(out, "**bold**") {
			t.Errorf("%s: expected raw Markdown:\n%q", name, out)
		}
	}
}

func TestGetNoColorAndBadStyle(t *testing.T) {
	f := &fake{reply: func(call) (int, string) { return 200, renderEmail }}
	code, out, errOut := runOpts(t, f, "", true, opts{outTerm: true, env: map[string]string{"NO_COLOR": "1"}}, "emails", "get", "em_1")
	// The plain style keeps emphasis markers but still lays out links and wraps.
	if code != 0 || strings.Contains(out, "\x1b") || !strings.Contains(out, "link https://example.com") {
		t.Errorf("NO_COLOR: code %d: %s\n%q", code, errOut, out)
	}
	code, _, errOut = runOpts(t, f, "", true, opts{outTerm: true, env: map[string]string{"GLAMOUR_STYLE": "no-such-style"}}, "emails", "get", "em_1")
	if code != 1 || !strings.Contains(errOut, `GLAMOUR_STYLE "no-such-style"`) {
		t.Errorf("bad style: code %d: %s", code, errOut)
	}
}

func TestPreviewFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "post.md")
	src := "---\nsubject: December update\nslug: dec\npublish_date: tomorrow\n---\n\n# Hello\n\nSome **bold** text.\n"
	if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fake{}
	code, out, errOut := run(t, f, "", false, "emails", "preview", file)
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if !strings.Contains(out, "Subject:     December update\nSlug:        dec\n") || !strings.Contains(out, "  Some **bold** text.\n") {
		t.Errorf("out:\n%s", out)
	}
	if strings.Contains(out, "\x1b") || strings.Contains(out, " \n") {
		t.Errorf("piped preview should be plain, without trailing spaces:\n%q", out)
	}
	if !strings.Contains(errOut, `unknown front matter key "publish_date"`) {
		t.Errorf("missing warning: %s", errOut)
	}
	if len(f.calls) != 0 {
		t.Errorf("preview must not call the API: %v", f.calls)
	}

	code, out, _ = runOpts(t, f, src, false, opts{outTerm: true}, "emails", "preview", "-")
	if code != 0 || !strings.Contains(out, "\x1b[") {
		t.Errorf("stdin on a terminal: code %d\n%q", code, out)
	}
}
