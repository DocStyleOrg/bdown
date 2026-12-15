package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New("secret")
	c.BaseURL = srv.URL + "/v1"
	c.Sleep = func(time.Duration) {}
	return c
}

func TestHeaders(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Token secret" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("X-API-Version"); got != DefaultVersion {
			t.Errorf("X-API-Version = %q", got)
		}
		if r.URL.Path != "/v1/ping" {
			t.Errorf("path = %q", r.URL.Path)
		}
	})
	if err := c.Do(context.Background(), Request{Method: "GET", Path: "/ping"}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestMissingKey(t *testing.T) {
	c := New("")
	err := c.Do(context.Background(), Request{Method: "GET", Path: "/ping"}, nil)
	if err == nil || !strings.Contains(err.Error(), "BUTTONDOWN_API_KEY") {
		t.Fatalf("err = %v", err)
	}
}

func TestListFollowsNext(t *testing.T) {
	var srvURL string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		if page == "" && r.URL.Query().Get("status") != "draft" {
			t.Errorf("first request lost query: %s", r.URL.RawQuery)
		}
		switch page {
		case "":
			fmt.Fprintf(w, `{"count":3,"next":"%s/v1/emails?page=2","results":[{"id":"a"},{"id":"b"}]}`, srvURL)
		case "2":
			fmt.Fprint(w, `{"count":3,"next":null,"results":[{"id":"c"}]}`)
		}
	})
	srvURL = strings.TrimSuffix(c.BaseURL, "/v1")

	items, total, err := List[Email](context.Background(), c, "/emails", map[string][]string{"status": {"draft"}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(items) != 3 || items[2].ID != "c" {
		t.Fatalf("got %d items, total %d: %+v", len(items), total, items)
	}

	items, _, err = List[Email](context.Background(), c, "/emails", map[string][]string{"status": {"draft"}}, 2)
	if err != nil || len(items) != 2 {
		t.Fatalf("limit: %d items, err %v", len(items), err)
	}
}

func TestRetryOn429(t *testing.T) {
	calls := 0
	var slept []time.Duration
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["subject"] != "hi" {
			t.Errorf("attempt %d body = %v", calls, body)
		}
		if calls < 3 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(429)
			return
		}
		fmt.Fprint(w, `{"id":"e1"}`)
	})
	c.Sleep = func(d time.Duration) { slept = append(slept, d) }
	var e Email
	if err := c.Do(context.Background(), Request{Method: "POST", Path: "/emails", Body: map[string]string{"subject": "hi"}}, &e); err != nil {
		t.Fatal(err)
	}
	if calls != 3 || e.ID != "e1" || len(slept) != 2 || slept[0] != 7*time.Second {
		t.Fatalf("calls=%d id=%q slept=%v", calls, e.ID, slept)
	}
}

func TestErrorDetail(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"code":"email_already_exists","detail":"That email address is already subscribed."}`)
	})
	err := c.Do(context.Background(), Request{Method: "POST", Path: "/subscribers"}, nil)
	if err == nil || !strings.Contains(err.Error(), "email_already_exists: That email address is already subscribed.") {
		t.Fatalf("err = %v", err)
	}
}

func TestTagNames(t *testing.T) {
	for raw, want := range map[string]string{
		`["a","b"]`:                  "a,b",
		`[{"id":"t1","name":"vip"}]`: "vip",
		`null`:                       "",
	} {
		got := strings.Join(Subscriber{Tags: json.RawMessage(raw)}.TagNames(), ",")
		if got != want {
			t.Errorf("%s: got %q want %q", raw, got, want)
		}
	}
}
