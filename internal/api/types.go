package api

import (
	"encoding/json"
	"strings"
)

// Email is the subset of the email object the CLI displays.
type Email struct {
	ID           string `json:"id"`
	Subject      string `json:"subject"`
	Description  string `json:"description"`
	Slug         string `json:"slug"`
	CanonicalURL string `json:"canonical_url"`
	Status       string `json:"status"`
	Body         string `json:"body"`
	PublishDate  string `json:"publish_date"`
	CreationDate string `json:"creation_date"`
	AbsoluteURL  string `json:"absolute_url"`
}

// Subscriber is the subset of the subscriber object the CLI displays.
type Subscriber struct {
	ID           string          `json:"id"`
	EmailAddress string          `json:"email_address"`
	Type         string          `json:"type"`
	Source       string          `json:"source"`
	Notes        string          `json:"notes"`
	CreationDate string          `json:"creation_date"`
	Tags         json.RawMessage `json:"tags"`
}

// TagNames returns tag names whether the API sends strings or tag objects.
func (s Subscriber) TagNames() []string {
	return tagNames(s.Tags)
}

func tagNames(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var names []string
	if json.Unmarshal(raw, &names) == nil {
		return names
	}
	names = nil // a failed decode can leave partial results

	var objs []struct {
		Name string `json:"name"`
		ID   string `json:"id"`
	}
	if json.Unmarshal(raw, &objs) == nil {
		for _, o := range objs {
			if o.Name != "" {
				names = append(names, o.Name)
			} else {
				names = append(names, o.ID)
			}
		}
	}
	return names
}

// Tag is a subscriber tag.
type Tag struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Color              string `json:"color"`
	Description        string `json:"description"`
	PublicDescription  string `json:"public_description"`
	SubscriberEditable bool   `json:"subscriber_editable"`
	CreationDate       string `json:"creation_date"`
}

// AnalyticsFields is the display order for GET /emails/{id}/analytics.
var AnalyticsFields = []string{
	"recipients", "attempts", "deliveries", "opens", "clicks",
	"temporary_failures", "permanent_failures", "unsubscriptions", "complaints",
	"subscriptions", "paid_subscriptions", "replies", "comments",
	"survey_responses", "webmentions", "social_mentions",
	"page_views_lifetime", "page_views_30", "page_views_7",
}

// ShortDate trims an ISO timestamp to "YYYY-MM-DD HH:MM".
func ShortDate(s string) string {
	if len(s) >= 16 {
		return strings.Replace(s[:16], "T", " ", 1)
	}
	return s
}
