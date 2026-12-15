// Package cli implements the bdown command-line interface.
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/DocStyleOrg/bdown/internal/api"
	"golang.org/x/term"
)

const usage = `bdown — manage a Buttondown newsletter from the terminal

Usage:
  bdown <command> <subcommand> [flags] [args]

Commands:
  ping                              Check the API key works
  emails      list|get|preview|create|update|edit|test|publish|stats|delete
  subs        list|count|get|add|update|unsubscribe|delete
  tags        list|create|delete

Run "bdown <command> -h" for details.

Environment:
  BUTTONDOWN_API_KEY       required (https://buttondown.com/keys)
  BUTTONDOWN_API_VERSION   default ` + api.DefaultVersion + `
  BUTTONDOWN_BASE_URL      default ` + api.DefaultBaseURL + `
`

// errUsage marks errors that should exit with status 2.
var errUsage = errors.New("usage")

type usageError struct{ msg string }

func (e usageError) Error() string   { return e.msg }
func (e usageError) Is(t error) bool { return t == errUsage }

func usagef(format string, a ...any) error { return usageError{fmt.Sprintf(format, a...)} }

// App holds I/O and dependencies so commands are testable.
type App struct {
	Out    io.Writer
	Err    io.Writer
	In     io.Reader
	Getenv func(string) string
	IsTTY  func() bool
	Now    func() time.Time
	// OutTerm reports whether Out is a terminal, and its width in columns.
	OutTerm func() (width int, ok bool)
	// Edit opens a file in the user's editor and returns when it is closed.
	Edit func(path string) error

	client *api.Client
	ctx    context.Context
}

// NewApp wires the real process environment.
func NewApp() *App {
	a := &App{
		Out:    os.Stdout,
		Err:    os.Stderr,
		In:     os.Stdin,
		Getenv: os.Getenv,
		IsTTY: func() bool {
			fi, err := os.Stdin.Stat()
			return err == nil && fi.Mode()&os.ModeCharDevice != 0
		},
		Now: time.Now,
		OutTerm: func() (int, bool) {
			fd := int(os.Stdout.Fd())
			if !term.IsTerminal(fd) {
				return 0, false
			}
			w, _, err := term.GetSize(fd)
			if err != nil {
				return 0, true
			}
			return w, true
		},
	}
	a.Edit = a.runEditor
	return a
}

// Run executes args (without the program name) and returns an exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	a.ctx = ctx
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(a.Out, usage)
		return 0
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Fprintln(a.Out, "bdown "+Version)
		return 0
	}

	var err error
	switch args[0] {
	case "ping":
		err = a.ping(args[1:])
	case "emails", "email":
		err = a.dispatch("emails", args[1:], map[string]func([]string) error{
			"list": a.emailsList, "ls": a.emailsList,
			"get": a.emailsGet, "show": a.emailsGet,
			"preview": a.emailsPreview,
			"create":  a.emailsCreate, "new": a.emailsCreate,
			"update":  a.emailsUpdate,
			"edit":    a.emailsEdit,
			"test":    a.emailsTest,
			"publish": a.emailsPublish, "send": a.emailsPublish,
			"stats": a.emailsStats, "analytics": a.emailsStats,
			"delete": a.emailsDelete, "rm": a.emailsDelete,
		})
	case "subs", "subscribers", "subscriber":
		err = a.dispatch("subs", args[1:], map[string]func([]string) error{
			"list": a.subsList, "ls": a.subsList,
			"count": a.subsCount,
			"get":   a.subsGet, "show": a.subsGet,
			"add":         a.subsAdd,
			"update":      a.subsUpdate,
			"unsubscribe": a.subsUnsubscribe,
			"delete":      a.subsDelete, "rm": a.subsDelete,
		})
	case "tags", "tag":
		err = a.dispatch("tags", args[1:], map[string]func([]string) error{
			"list": a.tagsList, "ls": a.tagsList,
			"create": a.tagsCreate,
			"delete": a.tagsDelete, "rm": a.tagsDelete,
		})
	default:
		err = usagef("unknown command %q", args[0])
	}

	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, errUsage):
		fmt.Fprintln(a.Err, "bdown:", err)
		fmt.Fprintln(a.Err, `Run "bdown -h" for usage.`)
		return 2
	default:
		fmt.Fprintln(a.Err, "bdown:", err)
		return 1
	}
}

func (a *App) dispatch(name string, args []string, cmds map[string]func([]string) error) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(a.Out, subUsage[name])
		if len(args) == 0 {
			return usagef("%s: missing subcommand", name)
		}
		return nil
	}
	fn, ok := cmds[args[0]]
	if !ok {
		return usagef("%s: unknown subcommand %q", name, args[0])
	}
	return fn(args[1:])
}

// api returns a lazily-built client.
func (a *App) api() *api.Client {
	if a.client == nil {
		c := api.New(strings.TrimSpace(a.Getenv("BUTTONDOWN_API_KEY")))
		if v := a.Getenv("BUTTONDOWN_API_VERSION"); v != "" {
			c.Version = v
		}
		if v := a.Getenv("BUTTONDOWN_BASE_URL"); v != "" {
			c.BaseURL = v
		}
		c.UserAgent = "bdown/" + Version
		a.client = c
	}
	return a.client
}

func (a *App) ping(args []string) error {
	fs := a.flags("ping", "bdown ping\n\nCheck that BUTTONDOWN_API_KEY is valid.")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	if err := a.api().Do(a.ctx, api.Request{Method: "GET", Path: "/ping"}, nil); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "ok (API version %s)\n", a.api().Version)
	return nil
}

// --- flag helpers ---------------------------------------------------------

func (a *App) flags(name, help string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.Err)
	fs.Usage = func() {
		fmt.Fprintln(a.Err, help)
		fmt.Fprintln(a.Err, "\nFlags:")
		fs.PrintDefaults()
	}
	return fs
}

// parse lets flags appear before or after positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, usageError{err.Error()}
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return pos, nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

// listFlag accepts repeated and comma-separated values.
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error {
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			*l = append(*l, p)
		}
	}
	return nil
}

// optString records whether a flag was set, so empty values can clear fields.
type optString struct {
	val string
	set bool
}

func (o *optString) String() string     { return o.val }
func (o *optString) Set(v string) error { o.val, o.set = v, true; return nil }

func exactArgs(pos []string, n int, what string) error {
	if len(pos) != n {
		return usagef("expected %s", what)
	}
	return nil
}

// --- output helpers -------------------------------------------------------

func (a *App) printJSON(v any) error {
	if raw, ok := v.(json.RawMessage); ok {
		var buf any
		if err := json.Unmarshal(raw, &buf); err == nil {
			v = buf
		}
	}
	enc := json.NewEncoder(a.Out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (a *App) table(header string, rows [][]string) {
	tw := tabwriter.NewWriter(a.Out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, header)
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	tw.Flush()
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// confirm asks a yes/no question. Without a terminal it refuses unless --yes was passed.
func (a *App) confirm(yes bool, prompt string) error {
	if yes {
		return nil
	}
	if !a.IsTTY() {
		return fmt.Errorf("refusing without confirmation: %s (pass --yes to proceed non-interactively)", prompt)
	}
	fmt.Fprintf(a.Err, "%s [y/N] ", prompt)
	line, _ := bufio.NewReader(a.In).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return nil
	}
	return errors.New("aborted")
}

// parseWhen accepts RFC 3339 or local "YYYY-MM-DD HH:MM" and returns UTC RFC 3339.
func (a *App) parseWhen(s string) (string, error) {
	s = strings.TrimSpace(s)
	var (
		t   time.Time
		err error
	)
	if t, err = time.Parse(time.RFC3339, s); err != nil {
		var ok bool
		for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
			if t, err = time.ParseInLocation(layout, s, time.Local); err == nil {
				ok = true
				break
			}
		}
		if !ok {
			return "", usagef("can't parse time %q (use RFC 3339 or \"YYYY-MM-DD HH:MM\" local time)", s)
		}
	}
	if !t.After(a.Now()) {
		return "", usagef("time %s is in the past", t.Local().Format("2006-01-02 15:04 MST"))
	}
	return t.UTC().Format(time.RFC3339), nil
}

func localTime(iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	return t.Local().Format("Mon 2006-01-02 15:04 MST")
}
