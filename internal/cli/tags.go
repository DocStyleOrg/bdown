package cli

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/DocStyleOrg/bdown/internal/api"
)

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (a *App) tagsList(args []string) error {
	fs := a.flags("tags list", "bdown tags list [--json]")
	asJSON := fs.Bool("json", false, "print raw JSON")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	if *asJSON {
		items, _, err := api.List[json.RawMessage](a.ctx, a.api(), "/tags", nil, 0)
		if err != nil {
			return err
		}
		return a.printJSON(items)
	}
	items, _, err := api.List[api.Tag](a.ctx, a.api(), "/tags", nil, 0)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(items))
	for _, t := range items {
		rows = append(rows, []string{t.ID, t.Name, t.Color, truncate(t.Description, 50)})
	}
	a.table("ID\tNAME\tCOLOR\tDESCRIPTION", rows)
	return nil
}

func (a *App) tagsCreate(args []string) error {
	fs := a.flags("tags create", "bdown tags create NAME [flags]")
	color := fs.String("color", "#6B7280", "hex color")
	desc := fs.String("description", "", "internal description")
	public := fs.String("public-description", "", "description shown to subscribers")
	editable := fs.Bool("subscriber-editable", false, "let subscribers add/remove this tag themselves")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return usagef("expected a tag NAME")
	}
	name := strings.Join(pos, " ")
	if !hexColor.MatchString(*color) {
		return usagef("--color must look like #RRGGBB")
	}
	body := map[string]any{"name": name, "color": *color, "subscriber_editable": *editable}
	if *desc != "" {
		body["description"] = *desc
	}
	if *public != "" {
		body["public_description"] = *public
	}
	var t api.Tag
	if err := a.api().Do(a.ctx, api.Request{Method: "POST", Path: "/tags", Body: body}, &t); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "Created tag %s (%s)\n", t.Name, t.ID)
	return nil
}

func (a *App) tagsDelete(args []string) error {
	fs := a.flags("tags delete", "bdown tags delete ID|NAME [--yes]\n\nRemoves the tag from every subscriber that has it.")
	yes := fs.Bool("yes", false, "don't ask for confirmation")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return usagef("expected a tag ID or NAME")
	}
	ref := strings.Join(pos, " ")
	tags, _, err := api.List[api.Tag](a.ctx, a.api(), "/tags", nil, 0)
	if err != nil {
		return err
	}
	var match *api.Tag
	for i := range tags {
		if tags[i].ID == ref || strings.EqualFold(tags[i].Name, ref) {
			match = &tags[i]
			break
		}
	}
	if match == nil {
		return fmt.Errorf("no tag with ID or name %q", ref)
	}
	if err := a.confirm(*yes, fmt.Sprintf("Delete tag %q (%s)?", match.Name, match.ID)); err != nil {
		return err
	}
	if err := a.api().Do(a.ctx, api.Request{Method: "DELETE", Path: "/tags/" + url.PathEscape(match.ID)}, nil); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "Deleted tag %s\n", match.Name)
	return nil
}
