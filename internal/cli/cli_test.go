package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type call struct {
	Method, Path, Query string
	Header              http.Header
	Body                map[string]any
}

type fake struct {
	mu    sync.Mutex
	calls []call
	reply func(c call) (int, string)
}

func (f *fake) last(method string) *call {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.calls) - 1; i >= 0; i-- {
		if f.calls[i].Method == method {
			return &f.calls[i]
		}
	}
	return nil
}

func run(t *testing.T, f *fake, stdin string, tty bool, args ...string) (int, string, string) {
	t.Helper()
	return runOpts(t, f, stdin, tty, opts{}, args...)
}

// runEdit is run with a fake editor for emails edit.
func runEdit(t *testing.T, f *fake, stdin string, tty bool, edit func(path string) error, args ...string) (int, string, string) {
	t.Helper()
	return runOpts(t, f, stdin, tty, opts{edit: edit}, args...)
}

// opts adjusts the environment run gives the App.
type opts struct {
	env     map[string]string       // added to the default environment
	outTerm bool                    // Out is a terminal
	edit    func(path string) error // fake editor; nil fails the test if opened
}

func runOpts(t *testing.T, f *fake, stdin string, tty bool, o opts, args ...string) (int, string, string) {
	t.Helper()
	edit := o.edit
	if edit == nil {
		edit = func(string) error { t.Fatal("editor opened unexpectedly"); return nil }
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := call{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Header: r.Header}
		_ = json.NewDecoder(r.Body).Decode(&c.Body)
		f.mu.Lock()
		f.calls = append(f.calls, c)
		f.mu.Unlock()
		status, body := 200, `{}`
		if f.reply != nil {
			status, body = f.reply(c)
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	defer srv.Close()

	var out, errb bytes.Buffer
	env := map[string]string{"BUTTONDOWN_API_KEY": "k", "BUTTONDOWN_BASE_URL": srv.URL + "/v1"}
	for k, v := range o.env {
		env[k] = v
	}
	app := &App{
		Out: &out, Err: &errb, In: strings.NewReader(stdin),
		Getenv: func(k string) string { return env[k] },
		IsTTY:  func() bool { return tty },
		Now:    func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) },
		OutTerm: func() (int, bool) {
			if o.outTerm {
				return 80, true
			}
			return 0, false
		},
		Edit: edit,
	}
	code := app.Run(context.Background(), args)
	return code, out.String(), errb.String()
}

func TestCreateFromFileIsDraft(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "post.md")
	if err := os.WriteFile(file, []byte("---\nsubject: \"Hello: world\"\nslug: hello\nfoo: bar\n---\n\n# Hi\n\nBody text.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	f := &fake{reply: func(c call) (int, string) {
		return 201, `{"id":"em_1","status":"draft","subject":"Hello: world"}`
	}}
	code, out, errOut := run(t, f, "", false, "emails", "create", file, "--description", "Preview")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	c := f.last("POST")
	if c.Path != "/v1/emails" {
		t.Fatalf("path %s", c.Path)
	}
	want := map[string]any{"subject": "Hello: world", "slug": "hello", "description": "Preview", "status": "draft", "body": "# Hi\n\nBody text.\n"}
	for k, v := range want {
		if c.Body[k] != v {
			t.Errorf("body[%s] = %q, want %q", k, c.Body[k], v)
		}
	}
	if _, ok := c.Body["publish_date"]; ok {
		t.Error("draft should not have publish_date")
	}
	if !strings.Contains(errOut, `unknown front matter key "foo"`) {
		t.Errorf("missing warning: %s", errOut)
	}
	if !strings.Contains(out, "Created draft em_1") {
		t.Errorf("out: %s", out)
	}
}

func TestScheduleRequiresConfirmationWithoutTTY(t *testing.T) {
	f := &fake{}
	code, _, errOut := run(t, f, "", false, "emails", "create", "--subject", "S", "--schedule", "2026-12-20T14:00:00Z")
	if code != 1 || !strings.Contains(errOut, "--yes") {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if f.last("POST") != nil {
		t.Fatal("must not POST without confirmation")
	}

	code, _, errOut = run(t, f, "", false, "emails", "create", "--subject", "S", "--schedule", "2026-12-20T14:00:00Z", "--yes")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	c := f.last("POST")
	if c.Body["status"] != "scheduled" || c.Body["publish_date"] != "2026-12-20T14:00:00Z" {
		t.Fatalf("body %v", c.Body)
	}
}

func TestSchedulePastRejected(t *testing.T) {
	code, _, errOut := run(t, &fake{}, "", false, "emails", "create", "--subject", "S", "--schedule", "2026-01-01T00:00:00Z", "--yes")
	if code != 2 || !strings.Contains(errOut, "in the past") {
		t.Fatalf("code %d: %s", code, errOut)
	}
}

func TestPublishPromptDeclined(t *testing.T) {
	f := &fake{reply: func(c call) (int, string) {
		return 200, `{"id":"em_1","status":"draft","subject":"Weekly"}`
	}}
	code, _, errOut := run(t, f, "n\n", true, "emails", "publish", "em_1")
	if code != 1 || !strings.Contains(errOut, `Send "Weekly" to subscribers NOW?`) || !strings.Contains(errOut, "aborted") {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if f.last("POST") != nil {
		t.Fatal("declined publish must not POST")
	}
}

func TestPublishConfirmed(t *testing.T) {
	f := &fake{reply: func(c call) (int, string) {
		if c.Method == "POST" {
			return 200, `{"id":"em_1","status":"about_to_send"}`
		}
		return 200, `{"id":"em_1","status":"draft","subject":"Weekly"}`
	}}
	code, out, errOut := run(t, f, "y\n", true, "emails", "publish", "em_1")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if c := f.last("POST"); c == nil || c.Path != "/v1/emails/em_1/publish" {
		t.Fatalf("publish call %+v", c)
	}
	if !strings.Contains(out, "about_to_send") {
		t.Errorf("out %s", out)
	}
}

func TestPublishAlreadySent(t *testing.T) {
	f := &fake{reply: func(c call) (int, string) { return 200, `{"id":"em_1","status":"sent"}` }}
	code, _, errOut := run(t, f, "", false, "emails", "publish", "em_1", "--yes")
	if code != 1 || !strings.Contains(errOut, "already sent") || f.last("POST") != nil {
		t.Fatalf("code %d: %s", code, errOut)
	}
}

func TestTestSend(t *testing.T) {
	f := &fake{}
	code, _, errOut := run(t, f, "", false, "emails", "test", "em_1", "--to", "a@x.com,b@x.com")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	c := f.last("POST")
	if c.Path != "/v1/emails/em_1/send-draft" || fmt.Sprint(c.Body["recipients"]) != "[a@x.com b@x.com]" {
		t.Fatalf("%+v", c)
	}
}

func TestSubsAddFromStdinWithMerge(t *testing.T) {
	f := &fake{reply: func(c call) (int, string) {
		if c.Body["email_address"] == "bad@x.com" {
			return 400, `{"detail":"invalid"}`
		}
		return 201, fmt.Sprintf(`{"email_address":%q,"type":"unactivated"}`, c.Body["email_address"])
	}}
	code, out, errOut := run(t, f, "a@x.com\n# comment\n\nbad@x.com\n", false, "subs", "add", "-", "--tag", "beta", "--merge")
	if code != 1 || !strings.Contains(errOut, "1 of 2 failed") || !strings.Contains(out, "added a@x.com") {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	first := f.calls[0]
	if first.Header.Get("X-Buttondown-Collision-Behavior") != "add" || fmt.Sprint(first.Body["tags"]) != "[beta]" {
		t.Fatalf("%+v", first)
	}
	if _, ok := first.Body["type"]; ok {
		t.Error("type must not be set without --skip-optin")
	}
}

func TestSubsUpdateTags(t *testing.T) {
	f := &fake{reply: func(c call) (int, string) {
		return 200, `{"email_address":"a@x.com","tags":["old","keep"]}`
	}}
	code, _, errOut := run(t, f, "", false, "subs", "update", "a+1@x.com", "--add-tag", "new,keep", "--remove-tag", "old")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	c := f.last("PATCH")
	if c.Path != "/v1/subscribers/a+1@x.com" || fmt.Sprint(c.Body["tags"]) != "[keep new]" {
		t.Fatalf("%+v", c)
	}
}

func TestSubsListFiltersAndFlagsAfterArgs(t *testing.T) {
	f := &fake{reply: func(c call) (int, string) {
		return 200, `{"count":1,"next":null,"results":[{"email_address":"a@x.com","type":"regular","tags":["vip"],"creation_date":"2026-01-02T03:04:05Z"}]}`
	}}
	code, out, errOut := run(t, f, "", false, "subs", "list", "--type", "regular", "--not-tag", "spam", "--csv")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	q := f.last("GET").Query
	if !strings.Contains(q, "type=regular") || !strings.Contains(q, "-tag=spam") {
		t.Errorf("query %s", q)
	}
	if !strings.Contains(out, "a@x.com,regular,vip,2026-01-02T03:04:05Z,") {
		t.Errorf("csv %q", out)
	}
}

func TestTagsDeleteByName(t *testing.T) {
	f := &fake{reply: func(c call) (int, string) {
		if c.Method == "GET" {
			return 200, `{"count":1,"next":null,"results":[{"id":"tag_9","name":"Beta Testers"}]}`
		}
		return 204, ``
	}}
	code, _, errOut := run(t, f, "", false, "tags", "delete", "beta", "testers", "--yes")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if c := f.last("DELETE"); c == nil || c.Path != "/v1/tags/tag_9" {
		t.Fatalf("%+v", c)
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{{"nope"}, {"emails", "nope"}, {"emails", "get"}, {"emails", "update", "x"}} {
		if code, _, _ := run(t, &fake{}, "", false, args...); code != 2 {
			t.Errorf("%v: code %d, want 2", args, code)
		}
	}
}

func TestParseDraftEdgeCases(t *testing.T) {
	d, _, err := parseDraft("no front matter\n---\nstill body")
	if err != nil || d.Body != "no front matter\n---\nstill body" || d.has["subject"] {
		t.Fatalf("%+v %v", d, err)
	}
	d, _, err = parseDraft("---\r\ntitle: 'It''s'\r\n---\r\nbody")
	if err != nil || d.Subject != "It's" || d.Body != "body" {
		t.Fatalf("%+v %v", d, err)
	}
	d, _, err = parseDraft("---\n---\nbody")
	if err != nil || d.Body != "body" {
		t.Fatalf("empty header: %+v %v", d, err)
	}
	if _, _, err = parseDraft("---\nsubject: x\nbody"); err == nil {
		t.Fatal("expected unclosed error")
	}
}
