package cli

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/DocStyleOrg/bdown/internal/api"
)

func subPath(idOrEmail string) string {
	return "/subscribers/" + url.PathEscape(idOrEmail)
}

// subFilters are shared by list and count.
type subFilters struct {
	types, notTypes, tags, notTags listFlag
	email                          *string
}

func (f *subFilters) register(fs *flag.FlagSet) {
	fs.Var(&f.types, "type", "filter by type, e.g. regular,unactivated,unsubscribed (repeatable)")
	fs.Var(&f.notTypes, "not-type", "exclude a type (repeatable)")
	fs.Var(&f.tags, "tag", "filter by tag (repeatable)")
	fs.Var(&f.notTags, "not-tag", "exclude a tag (repeatable)")
	f.email = fs.String("email", "", "filter by email address substring")
}

func (a *App) subsQuery(f *subFilters) url.Values {
	q := url.Values{}
	for _, t := range f.types {
		q.Add("type", t)
	}
	for _, t := range f.notTypes {
		q.Add("-type", t)
	}
	for _, t := range f.tags {
		q.Add("tag", t)
	}
	for _, t := range f.notTags {
		q.Add("-tag", t)
	}
	if *f.email != "" {
		q.Set("email_address", *f.email)
	}
	return q
}

func (a *App) subsList(args []string) error {
	fs := a.flags("subs list", "bdown subs list [flags]")
	var f subFilters
	f.register(fs)
	limit := fs.Int("limit", 50, "max results (0 = all)")
	order := fs.String("order", "-creation_date", "ordering field; prefix - for descending")
	asJSON := fs.Bool("json", false, "print raw JSON")
	asCSV := fs.Bool("csv", false, "print CSV (email,type,tags,created,notes)")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	q := a.subsQuery(&f)
	q.Set("ordering", *order)

	if *asJSON {
		items, _, err := api.List[json.RawMessage](a.ctx, a.api(), "/subscribers", q, *limit)
		if err != nil {
			return err
		}
		return a.printJSON(items)
	}
	items, total, err := api.List[api.Subscriber](a.ctx, a.api(), "/subscribers", q, *limit)
	if err != nil {
		return err
	}
	if *asCSV {
		w := csv.NewWriter(a.Out)
		_ = w.Write([]string{"email_address", "type", "tags", "creation_date", "notes"})
		for _, s := range items {
			_ = w.Write([]string{s.EmailAddress, s.Type, strings.Join(s.TagNames(), ";"), s.CreationDate, s.Notes})
		}
		w.Flush()
		return w.Error()
	}
	rows := make([][]string, 0, len(items))
	for _, s := range items {
		rows = append(rows, []string{s.EmailAddress, s.Type, truncate(strings.Join(s.TagNames(), ","), 40), api.ShortDate(s.CreationDate)})
	}
	a.table("EMAIL\tTYPE\tTAGS\tCREATED", rows)
	if total > len(items) {
		fmt.Fprintf(a.Err, "(showing %d of %d; use --limit 0 for all)\n", len(items), total)
	}
	return nil
}

func (a *App) subsCount(args []string) error {
	fs := a.flags("subs count", "bdown subs count [flags]\n\nWith no --type, counts every subscriber record, including unsubscribed ones.")
	var f subFilters
	f.register(fs)
	if _, err := parse(fs, args); err != nil {
		return err
	}
	n, err := api.Count(a.ctx, a.api(), "/subscribers", a.subsQuery(&f))
	if err != nil {
		return err
	}
	fmt.Fprintln(a.Out, n)
	return nil
}

func (a *App) subsGet(args []string) error {
	fs := a.flags("subs get", "bdown subs get ID|EMAIL [--json]")
	asJSON := fs.Bool("json", false, "print raw JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := exactArgs(pos, 1, "a subscriber ID or email address"); err != nil {
		return err
	}
	var raw json.RawMessage
	if err := a.api().Do(a.ctx, api.Request{Method: "GET", Path: subPath(pos[0])}, &raw); err != nil {
		return err
	}
	if *asJSON {
		return a.printJSON(raw)
	}
	var s api.Subscriber
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	a.printSub(s)
	return nil
}

func (a *App) printSub(s api.Subscriber) {
	fmt.Fprintf(a.Out, "ID:      %s\n", s.ID)
	fmt.Fprintf(a.Out, "Email:   %s\n", s.EmailAddress)
	fmt.Fprintf(a.Out, "Type:    %s\n", s.Type)
	fmt.Fprintf(a.Out, "Tags:    %s\n", strings.Join(s.TagNames(), ", "))
	if s.Source != "" {
		fmt.Fprintf(a.Out, "Source:  %s\n", s.Source)
	}
	fmt.Fprintf(a.Out, "Created: %s\n", api.ShortDate(s.CreationDate))
	if s.Notes != "" {
		fmt.Fprintf(a.Out, "Notes:   %s\n", s.Notes)
	}
}

func (a *App) subsAdd(args []string) error {
	fs := a.flags("subs add", "bdown subs add EMAIL... [flags]\nbdown subs add - < emails.txt\n\nNew subscribers get a double opt-in email unless --skip-optin is set.")
	var tags listFlag
	fs.Var(&tags, "tag", "tag to apply (repeatable)")
	notes := fs.String("notes", "", "private notes")
	skipOptin := fs.Bool("skip-optin", false, "add as active (type regular) without a confirmation email; only for people who already agreed")
	merge := fs.Bool("merge", false, "if the address exists, merge tags/notes into it instead of failing")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	var emails []string
	for _, p := range pos {
		if p != "-" {
			emails = append(emails, p)
			continue
		}
		sc := bufio.NewScanner(a.In)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line != "" && !strings.HasPrefix(line, "#") {
				emails = append(emails, line)
			}
		}
		if err := sc.Err(); err != nil {
			return err
		}
	}
	if len(emails) == 0 {
		return usagef("expected at least one email address")
	}

	headers := map[string]string{}
	if *merge {
		headers["X-Buttondown-Collision-Behavior"] = "add"
	}
	var failed int
	for _, e := range emails {
		body := map[string]any{"email_address": e}
		if len(tags) > 0 {
			body["tags"] = []string(tags)
		}
		if *notes != "" {
			body["notes"] = *notes
		}
		if *skipOptin {
			body["type"] = "regular"
		}
		var s api.Subscriber
		if err := a.api().Do(a.ctx, api.Request{Method: "POST", Path: "/subscribers", Body: body, Headers: headers}, &s); err != nil {
			failed++
			fmt.Fprintf(a.Err, "%s: %v\n", e, err)
			continue
		}
		fmt.Fprintf(a.Out, "added %s (%s)\n", s.EmailAddress, s.Type)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d failed", failed, len(emails))
	}
	return nil
}

func (a *App) subsUpdate(args []string) error {
	fs := a.flags("subs update", "bdown subs update ID|EMAIL [flags]")
	var addTags, rmTags listFlag
	fs.Var(&addTags, "add-tag", "add a tag (repeatable)")
	fs.Var(&rmTags, "remove-tag", "remove a tag (repeatable)")
	var notes, email optString
	fs.Var(&notes, "notes", "replace private notes")
	fs.Var(&email, "email", "change the email address")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := exactArgs(pos, 1, "a subscriber ID or email address"); err != nil {
		return err
	}
	body := map[string]any{}
	if notes.set {
		body["notes"] = notes.val
	}
	if email.set {
		body["email_address"] = email.val
	}
	if len(addTags) > 0 || len(rmTags) > 0 {
		var cur api.Subscriber
		if err := a.api().Do(a.ctx, api.Request{Method: "GET", Path: subPath(pos[0])}, &cur); err != nil {
			return err
		}
		body["tags"] = mergeTags(cur.TagNames(), addTags, rmTags)
	}
	if len(body) == 0 {
		return usagef("nothing to update: pass --add-tag, --remove-tag, --notes or --email")
	}
	var s api.Subscriber
	if err := a.api().Do(a.ctx, api.Request{Method: "PATCH", Path: subPath(pos[0]), Body: body}, &s); err != nil {
		return err
	}
	a.printSub(s)
	return nil
}

// mergeTags applies additions and removals, keeping order and dropping duplicates.
func mergeTags(cur, add, remove []string) []string {
	out := []string{}
	for _, t := range append(slices.Clone(cur), add...) {
		if !slices.Contains(out, t) && !slices.Contains(remove, t) {
			out = append(out, t)
		}
	}
	return out
}

func (a *App) subsUnsubscribe(args []string) error {
	fs := a.flags("subs unsubscribe", "bdown subs unsubscribe ID|EMAIL [--yes]\n\nKeeps the record but stops sending to this address.")
	yes := fs.Bool("yes", false, "don't ask for confirmation")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := exactArgs(pos, 1, "a subscriber ID or email address"); err != nil {
		return err
	}
	if err := a.confirm(*yes, fmt.Sprintf("Unsubscribe %s?", pos[0])); err != nil {
		return err
	}
	var s api.Subscriber
	if err := a.api().Do(a.ctx, api.Request{Method: "PATCH", Path: subPath(pos[0]), Body: map[string]any{"type": "unsubscribed"}}, &s); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "%s: %s\n", s.EmailAddress, s.Type)
	return nil
}

func (a *App) subsDelete(args []string) error {
	fs := a.flags("subs delete", "bdown subs delete ID|EMAIL [--yes]\n\nPermanently deletes the subscriber record. Prefer \"unsubscribe\" to keep history.")
	yes := fs.Bool("yes", false, "don't ask for confirmation")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := exactArgs(pos, 1, "a subscriber ID or email address"); err != nil {
		return err
	}
	if err := a.confirm(*yes, fmt.Sprintf("Permanently delete subscriber %s?", pos[0])); err != nil {
		return err
	}
	if err := a.api().Do(a.ctx, api.Request{Method: "DELETE", Path: subPath(pos[0])}, nil); err != nil {
		var apiErr *api.Error
		if errors.As(err, &apiErr) && apiErr.Status == 404 {
			return fmt.Errorf("no subscriber %s", pos[0])
		}
		return err
	}
	fmt.Fprintf(a.Out, "Deleted %s\n", pos[0])
	return nil
}
