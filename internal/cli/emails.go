package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"

	"github.com/DocStyleOrg/bdown/internal/api"
)

func emailPath(id string, suffix ...string) string {
	p := "/emails/" + url.PathEscape(id)
	for _, s := range suffix {
		p += "/" + s
	}
	return p
}

func (a *App) emailsList(args []string) error {
	fs := a.flags("emails list", "bdown emails list [flags]")
	var status listFlag
	fs.Var(&status, "status", "filter by status, e.g. draft,scheduled,sent (repeatable)")
	subject := fs.String("subject", "", "filter by subject substring")
	limit := fs.Int("limit", 25, "max results (0 = all)")
	order := fs.String("order", "-creation_date", "ordering field; prefix - for descending")
	asJSON := fs.Bool("json", false, "print raw JSON")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	q := url.Values{"ordering": {*order}, "excluded_fields": {"body"}}
	for _, s := range status {
		q.Add("status", s)
	}
	if *subject != "" {
		q.Set("subject", *subject)
	}
	if *asJSON {
		items, _, err := api.List[json.RawMessage](a.ctx, a.api(), "/emails", q, *limit)
		if err != nil {
			return err
		}
		return a.printJSON(items)
	}
	items, total, err := api.List[api.Email](a.ctx, a.api(), "/emails", q, *limit)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(items))
	for _, e := range items {
		rows = append(rows, []string{e.ID, e.Status, api.ShortDate(e.PublishDate), truncate(e.Subject, 70)})
	}
	a.table("ID\tSTATUS\tPUBLISH DATE\tSUBJECT", rows)
	if total > len(items) {
		fmt.Fprintf(a.Err, "(showing %d of %d; use --limit 0 for all)\n", len(items), total)
	}
	return nil
}

func (a *App) emailsGet(args []string) error {
	fs := a.flags("emails get", "bdown emails get ID [flags]\n\nOn a terminal the body is rendered; --raw or a pipe gives Markdown.")
	asJSON := fs.Bool("json", false, "print raw JSON")
	bodyOnly := fs.Bool("body", false, "print only the body (Markdown, never rendered)")
	rawBody := fs.Bool("raw", false, "print the body as Markdown instead of rendering it on a terminal")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := exactArgs(pos, 1, "an email ID"); err != nil {
		return err
	}
	var raw json.RawMessage
	if err := a.api().Do(a.ctx, api.Request{Method: "GET", Path: emailPath(pos[0])}, &raw); err != nil {
		return err
	}
	if *asJSON {
		return a.printJSON(raw)
	}
	var e api.Email
	if err := json.Unmarshal(raw, &e); err != nil {
		return err
	}
	if *bodyOnly {
		_, err := io.WriteString(a.Out, e.Body)
		return err
	}
	a.printEmail(e)
	if _, tty := a.outTerm(); tty && !*rawBody {
		out, err := a.renderMarkdown(e.Body, true)
		if err != nil {
			return err
		}
		_, err = io.WriteString(a.Out, out)
		return err
	}
	fmt.Fprintln(a.Out)
	fmt.Fprintln(a.Out, e.Body)
	return nil
}

func (a *App) printEmail(e api.Email) {
	fmt.Fprintf(a.Out, "ID:          %s\n", e.ID)
	fmt.Fprintf(a.Out, "Subject:     %s\n", e.Subject)
	fmt.Fprintf(a.Out, "Status:      %s\n", e.Status)
	if e.PublishDate != "" {
		fmt.Fprintf(a.Out, "Publish:     %s\n", localTime(e.PublishDate))
	}
	if e.Description != "" {
		fmt.Fprintf(a.Out, "Description: %s\n", e.Description)
	}
	if e.Slug != "" {
		fmt.Fprintf(a.Out, "Slug:        %s\n", e.Slug)
	}
	if e.AbsoluteURL != "" {
		fmt.Fprintf(a.Out, "URL:         %s\n", e.AbsoluteURL)
	}
}

// emailFields are the content flags shared by create and update.
type emailFields struct {
	subject, description, slug, canonical, bodyFile optString
}

func (f *emailFields) register(fs *flag.FlagSet) {
	fs.Var(&f.subject, "subject", "subject line (overrides front matter)")
	fs.Var(&f.description, "description", "preview/description text")
	fs.Var(&f.slug, "slug", "archive URL slug")
	fs.Var(&f.canonical, "canonical-url", "canonical URL")
	fs.Var(&f.bodyFile, "body-file", `read body from this file ("-" for stdin) instead of FILE.md`)
}

// payload merges an optional Markdown file with flags. Flags win.
func (a *App) emailPayload(f *emailFields, file string) (map[string]any, error) {
	if file != "" && f.bodyFile.set {
		return nil, usagef("give either FILE.md or --body-file, not both")
	}
	p := map[string]any{}
	src := file
	if f.bodyFile.set {
		src = f.bodyFile.val
	}
	if src != "" {
		var data []byte
		var err error
		if src == "-" {
			data, err = io.ReadAll(a.In)
		} else {
			data, err = os.ReadFile(src)
		}
		if err != nil {
			return nil, err
		}
		d, warnings, err := parseDraft(string(data))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", src, err)
		}
		for _, w := range warnings {
			fmt.Fprintf(a.Err, "warning: %s: %s\n", src, w)
		}
		p["body"] = d.Body
		if d.has["subject"] {
			p["subject"] = d.Subject
		}
		if d.has["description"] {
			p["description"] = d.Description
		}
		if d.has["slug"] {
			p["slug"] = d.Slug
		}
		if d.has["canonical_url"] {
			p["canonical_url"] = d.CanonicalURL
		}
	}
	for key, o := range map[string]optString{
		"subject": f.subject, "description": f.description,
		"slug": f.slug, "canonical_url": f.canonical,
	} {
		if o.set {
			p[key] = o.val
		}
	}
	return p, nil
}

func (a *App) emailsCreate(args []string) error {
	fs := a.flags("emails create", "bdown emails create [FILE.md] [flags]\n\nCreates a draft. With --schedule, it is sent to subscribers at that time.")
	var f emailFields
	f.register(fs)
	schedule := fs.String("schedule", "", `schedule sending at TIME (RFC 3339 or local "YYYY-MM-DD HH:MM")`)
	yes := fs.Bool("yes", false, "don't ask for confirmation when scheduling")
	asJSON := fs.Bool("json", false, "print raw JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return usagef("expected at most one FILE.md")
	}
	file := ""
	if len(pos) == 1 {
		file = pos[0]
	}
	p, err := a.emailPayload(&f, file)
	if err != nil {
		return err
	}
	if s, _ := p["subject"].(string); s == "" {
		return usagef("a subject is required (--subject or front matter)")
	}
	if _, ok := p["body"]; !ok {
		p["body"] = ""
	}
	p["status"] = "draft"
	if *schedule != "" {
		when, err := a.parseWhen(*schedule)
		if err != nil {
			return err
		}
		if err := a.confirm(*yes, fmt.Sprintf("Schedule %q to send to subscribers at %s?", p["subject"], localTime(when))); err != nil {
			return err
		}
		p["status"] = "scheduled"
		p["publish_date"] = when
	}

	var raw json.RawMessage
	if err := a.api().Do(a.ctx, api.Request{Method: "POST", Path: "/emails", Body: p}, &raw); err != nil {
		return err
	}
	if *asJSON {
		return a.printJSON(raw)
	}
	var e api.Email
	_ = json.Unmarshal(raw, &e)
	fmt.Fprintf(a.Out, "Created %s %s\n", e.Status, e.ID)
	a.printEmail(e)
	return nil
}

func (a *App) emailsUpdate(args []string) error {
	fs := a.flags("emails update", "bdown emails update ID [FILE.md] [flags]\n\nOnly fields you pass are changed.")
	var f emailFields
	f.register(fs)
	asJSON := fs.Bool("json", false, "print raw JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 || len(pos) > 2 {
		return usagef("expected ID [FILE.md]")
	}
	file := ""
	if len(pos) == 2 {
		file = pos[1]
	}
	p, err := a.emailPayload(&f, file)
	if err != nil {
		return err
	}
	if len(p) == 0 {
		return usagef("nothing to update: pass FILE.md or a flag like --subject")
	}
	var raw json.RawMessage
	if err := a.api().Do(a.ctx, api.Request{Method: "PATCH", Path: emailPath(pos[0]), Body: p}, &raw); err != nil {
		return err
	}
	if *asJSON {
		return a.printJSON(raw)
	}
	var e api.Email
	_ = json.Unmarshal(raw, &e)
	fmt.Fprintf(a.Out, "Updated %s\n", e.ID)
	a.printEmail(e)
	return nil
}

func (a *App) emailsTest(args []string) error {
	fs := a.flags("emails test", "bdown emails test ID --to ADDR[,ADDR...]\n\nSends a test copy of a draft. Subscribers don't receive it.")
	var to listFlag
	fs.Var(&to, "to", "recipient address (repeatable or comma-separated)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := exactArgs(pos, 1, "an email ID"); err != nil {
		return err
	}
	if len(to) == 0 {
		return usagef("--to is required")
	}
	body := map[string]any{"recipients": []string(to)}
	if err := a.api().Do(a.ctx, api.Request{Method: "POST", Path: emailPath(pos[0], "send-draft"), Body: body}, nil); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "Sent test of %s to %s\n", pos[0], to.String())
	return nil
}

func (a *App) emailsPublish(args []string) error {
	fs := a.flags("emails publish", "bdown emails publish ID [--at TIME] [--yes]\n\nSends the email to your subscribers, now or at TIME. This can't be undone once sent.")
	at := fs.String("at", "", `send at TIME instead of now (RFC 3339 or local "YYYY-MM-DD HH:MM")`)
	yes := fs.Bool("yes", false, "don't ask for confirmation")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := exactArgs(pos, 1, "an email ID"); err != nil {
		return err
	}
	var e api.Email
	if err := a.api().Do(a.ctx, api.Request{Method: "GET", Path: emailPath(pos[0]), Query: url.Values{"excluded_fields": {"body"}}}, &e); err != nil {
		return err
	}
	if e.Status == "sent" || e.Status == "in_flight" || e.Status == "about_to_send" {
		return fmt.Errorf("email %s is already %s", e.ID, e.Status)
	}
	body := map[string]any{}
	prompt := fmt.Sprintf("Send %q to subscribers NOW?", e.Subject)
	if *at != "" {
		when, err := a.parseWhen(*at)
		if err != nil {
			return err
		}
		body["publish_date"] = when
		prompt = fmt.Sprintf("Schedule %q to send to subscribers at %s?", e.Subject, localTime(when))
	}
	if err := a.confirm(*yes, prompt); err != nil {
		return err
	}
	var out api.Email
	if err := a.api().Do(a.ctx, api.Request{Method: "POST", Path: emailPath(e.ID, "publish"), Body: body}, &out); err != nil {
		return err
	}
	status := out.Status
	if status == "" {
		status = "published"
	}
	fmt.Fprintf(a.Out, "%s: %s\n", e.ID, status)
	return nil
}

func (a *App) emailsStats(args []string) error {
	fs := a.flags("emails stats", "bdown emails stats ID [--json]")
	asJSON := fs.Bool("json", false, "print raw JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := exactArgs(pos, 1, "an email ID"); err != nil {
		return err
	}
	var raw json.RawMessage
	if err := a.api().Do(a.ctx, api.Request{Method: "GET", Path: emailPath(pos[0], "analytics")}, &raw); err != nil {
		return err
	}
	if *asJSON {
		return a.printJSON(raw)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	num := func(k string) (float64, bool) {
		v, ok := m[k]
		if !ok {
			return 0, false
		}
		f, err := strconv.ParseFloat(string(v), 64)
		return f, err == nil
	}
	var rows [][]string
	for _, k := range api.AnalyticsFields {
		v, ok := num(k)
		if !ok {
			continue
		}
		row := []string{k, strconv.FormatFloat(v, 'f', -1, 64), ""}
		if d, ok := num("deliveries"); ok && d > 0 && (k == "opens" || k == "clicks" || k == "unsubscriptions") {
			row[2] = fmt.Sprintf("%.1f%% of deliveries", v/d*100)
		}
		rows = append(rows, row)
	}
	a.table("METRIC\tVALUE\t", rows)
	return nil
}

func (a *App) emailsDelete(args []string) error {
	fs := a.flags("emails delete", "bdown emails delete ID [--yes]")
	yes := fs.Bool("yes", false, "don't ask for confirmation")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := exactArgs(pos, 1, "an email ID"); err != nil {
		return err
	}
	if err := a.confirm(*yes, fmt.Sprintf("Delete email %s?", pos[0])); err != nil {
		return err
	}
	if err := a.api().Do(a.ctx, api.Request{Method: "DELETE", Path: emailPath(pos[0])}, nil); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "Deleted %s\n", pos[0])
	return nil
}
