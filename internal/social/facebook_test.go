package social_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"house-tracker/internal/social"
	"house-tracker/internal/tracker"
)

type call struct {
	Path, Auth string
	Body       map[string]any
}

func fakeApify(t *testing.T, status int, responses ...string) (*httptest.Server, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, call{Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Body: body})
		w.WriteHeader(status)
		w.Write([]byte(responses[len(calls)-1]))
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

var kostGroup = social.Group{URL: "https://www.facebook.com/groups/infokostjakarta", HouseType: tracker.Kost}

const posts = `[
  {"id": "old", "url": "https://www.facebook.com/groups/1/posts/old", "time": "2026-11-01T08:00:00.000Z", "text": "kost tebet 1jt WA 0812"},
  {"id": "new", "url": "https://www.facebook.com/groups/1/posts/new", "time": "2026-11-03T08:00:00.000Z", "text": "kost setiabudi 1,2jt"},
  {"url": "https://www.facebook.com/groups/private", "error": "Group is private"}
]`

func TestPageReadsTheNewestPostsOfAGroup(t *testing.T) {
	srv, calls := fakeApify(t, 200, posts)
	fb, err := social.NewFacebook(srv.URL, "apify_api_secret", []social.Group{kostGroup}, 30)
	if err != nil {
		t.Fatal(err)
	}

	items, next, err := fb.Page(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}

	c := (*calls)[0]
	if c.Path != "/v2/acts/apify~facebook-groups-scraper/run-sync-get-dataset-items" || c.Auth != "Bearer apify_api_secret" {
		t.Errorf("call = %s with %q", c.Path, c.Auth)
	}
	start := c.Body["startUrls"].([]any)[0].(map[string]any)["url"]
	if start != kostGroup.URL || c.Body["resultsLimit"] != float64(30) || c.Body["viewOption"] != "CHRONOLOGICAL" {
		t.Errorf("input = %v", c.Body)
	}
	if len(items) != 2 || items[0].ID != "new" || items[1].ID != "old" || next != "" {
		t.Fatalf("items = %+v, next = %q; want new then old, skipping the error item, and no next page", items, next)
	}
	p := items[0].Post
	if p == nil || p.Text != "kost setiabudi 1,2jt" || p.URL != "https://www.facebook.com/groups/1/posts/new" || p.HouseType != tracker.Kost || items[0].Listing != nil {
		t.Errorf("first item = %+v", items[0])
	}
}

func TestPageRunsOneGroupPerPage(t *testing.T) {
	srv, calls := fakeApify(t, 200, `[{"id": "a", "text": "x"}]`, `[{"id": "b", "text": "y"}]`)
	kontrakan := social.Group{URL: "https://www.facebook.com/groups/kontrakanjakarta", HouseType: tracker.Kontrakan}
	fb, err := social.NewFacebook(srv.URL, "t", []social.Group{kostGroup, kontrakan}, 5)
	if err != nil {
		t.Fatal(err)
	}

	first, next, err := fb.Page(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	second, last, err := fb.Page(context.Background(), next)
	if err != nil {
		t.Fatal(err)
	}

	if first[0].ID != "a" || second[0].ID != "b" || second[0].Post.HouseType != tracker.Kontrakan || last != "" || len(*calls) != 2 {
		t.Errorf("pages = %+v / %+v, final cursor %q", first, second, last)
	}
}

func TestPageReportsApifyErrorsWithoutTheToken(t *testing.T) {
	srv, _ := fakeApify(t, 401, `{"error": {"type": "user-or-token-not-found", "message": "User was not found or authentication token is not valid"}}`)
	fb, err := social.NewFacebook(srv.URL, "apify_api_secret", []social.Group{kostGroup}, 5)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = fb.Page(context.Background(), "")

	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "token is not valid") || strings.Contains(err.Error(), "apify_api_secret") {
		t.Errorf("error = %v, want the 401 with apify's message and no token", err)
	}
}

func TestNewFacebookRefusesMissingSettings(t *testing.T) {
	for name, args := range map[string]struct {
		token  string
		groups []social.Group
		posts  int
	}{
		"no token":      {"", []social.Group{kostGroup}, 5},
		"no groups":     {"t", nil, 5},
		"no posts":      {"t", []social.Group{kostGroup}, 0},
		"no group url":  {"t", []social.Group{{HouseType: tracker.Kost}}, 5},
		"no house type": {"t", []social.Group{{URL: kostGroup.URL}}, 5},
	} {
		if _, err := social.NewFacebook("https://api.apify.com", args.token, args.groups, args.posts); err == nil {
			t.Errorf("%s: NewFacebook succeeded, want error", name)
		}
	}
}
