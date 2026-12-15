package cli

import (
	"fmt"
	"strings"
)

// Draft is the content of a Markdown file with optional front matter.
type Draft struct {
	Subject      string
	Description  string
	Slug         string
	CanonicalURL string
	Body         string
	has          map[string]bool
}

// parseDraft reads simple "key: value" front matter delimited by "---" lines.
// Supported keys: subject (or title), description, slug, canonical_url.
func parseDraft(src string) (Draft, []string, error) {
	d := Draft{has: map[string]bool{}}
	var warnings []string
	src = strings.TrimPrefix(src, "\ufeff")
	norm := strings.ReplaceAll(src, "\r\n", "\n")

	if !strings.HasPrefix(norm, "---\n") {
		d.Body = src
		return d, nil, nil
	}
	// Prefix with "\n" so an empty header ("---\n---\n") matches the same closing pattern.
	rest := "\n" + norm[len("---\n"):] + "\n"
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return d, nil, fmt.Errorf("front matter starts with --- but has no closing ---")
	}
	header := rest[:end]
	body := rest[end+len("\n---\n"):]
	body = strings.TrimSuffix(body, "\n") // undo the newline added above
	d.Body = strings.TrimLeft(body, "\n")

	for i, line := range strings.Split(header, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			return d, nil, fmt.Errorf("front matter line %d: expected \"key: value\"", i+1)
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = unquote(strings.TrimSpace(val))
		switch key {
		case "subject", "title":
			d.Subject = val
			d.has["subject"] = true
		case "description":
			d.Description = val
			d.has["description"] = true
		case "slug":
			d.Slug = val
			d.has["slug"] = true
		case "canonical_url":
			d.CanonicalURL = val
			d.has["canonical_url"] = true
		default:
			warnings = append(warnings, fmt.Sprintf("ignoring unknown front matter key %q", key))
		}
	}
	return d, warnings, nil
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		inner := s[1 : len(s)-1]
		if s[0] == '"' {
			inner = strings.ReplaceAll(inner, `\"`, `"`)
		} else {
			inner = strings.ReplaceAll(inner, `''`, `'`)
		}
		return inner
	}
	return s
}
