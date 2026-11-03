package social_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yeremi777/house-tracker/internal/social"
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

const kostGroup = "https://www.facebook.com/groups/infokostjakarta"

const posts = `[
  {"id": "old", "url": "https://www.facebook.com/groups/1/posts/old", "time": "2026-11-01T08:00:00.000Z", "text": "kost tebet 1jt WA 0812"},
  {"id": "new", "url": "https://www.facebook.com/groups/1/posts/new", "time": "2026-11-03T08:00:00.000Z", "text": "kost setiabudi 1,2jt"},
  {"url": "https://www.facebook.com/groups/private", "error": "Group is private"}
]`

func TestPageReadsTheNewestPostsOfAGroup(t *testing.T) {
	srv, calls := fakeApify(t, 200, posts)
	fb, err := social.NewFacebook(srv.URL, "apify_api_secret", []string{kostGroup}, 30)
	if err != nil {
		t.Fatal(err)
	}

	items, next, err := fb.Page(context.Background(), kostGroup, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	if fb.Name() != "facebook" {
		t.Errorf("name = %q, want facebook", fb.Name())
	}
	c := (*calls)[0]
	if c.Path != "/v2/acts/apify~facebook-groups-scraper/run-sync-get-dataset-items" || c.Auth != "Bearer apify_api_secret" {
		t.Errorf("call = %s with %q", c.Path, c.Auth)
	}
	start := c.Body["startUrls"].([]any)[0].(map[string]any)["url"]
	if start != kostGroup || c.Body["resultsLimit"] != float64(30) || c.Body["viewOption"] != "CHRONOLOGICAL" {
		t.Errorf("input = %v", c.Body)
	}
	if len(items) != 2 || items[0].ID != "new" || items[1].ID != "old" || next != "" {
		t.Fatalf("items = %+v, next = %q; want new then old, skipping the error item, and no next page", items, next)
	}
	p := items[0].Post
	if p == nil || p.Text != "kost setiabudi 1,2jt" || p.URL != "https://www.facebook.com/groups/1/posts/new" || items[0].Listing != nil {
		t.Errorf("first item = %+v", items[0])
	}
	if want := time.Date(2026, 11, 3, 8, 0, 0, 0, time.UTC); p == nil || !p.PostedAt.Equal(want) {
		t.Errorf("first item posted at %v, want %v", p.PostedAt, want)
	}
}

func TestPageAsksApifyOnlyForPostsNewerThanSince(t *testing.T) {
	srv, calls := fakeApify(t, 200, posts, posts)
	fb, err := social.NewFacebook(srv.URL, "apify_api_secret", []string{kostGroup}, 30)
	if err != nil {
		t.Fatal(err)
	}
	wib := time.FixedZone("WIB", 7*60*60)

	if _, _, err := fb.Page(context.Background(), kostGroup, time.Date(2026, 11, 3, 15, 4, 5, 0, wib)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fb.Page(context.Background(), kostGroup, time.Time{}); err != nil {
		t.Fatal(err)
	}

	if got := (*calls)[0].Body["onlyPostsNewerThan"]; got != "2026-11-03T08:04:05" {
		t.Errorf("onlyPostsNewerThan = %v, want the since time in UTC", got)
	}
	if got, ok := (*calls)[1].Body["onlyPostsNewerThan"]; ok {
		t.Errorf("onlyPostsNewerThan = %v without a since, want it left out", got)
	}
}

func TestPageRunsOneGroupPerPage(t *testing.T) {
	srv, calls := fakeApify(t, 200, `[{"id": "a", "text": "x"}]`, `[{"id": "b", "text": "y"}]`)
	fb, err := social.NewFacebook(srv.URL, "t", []string{kostGroup, "https://www.facebook.com/groups/kontrakanjakarta"}, 5)
	if err != nil {
		t.Fatal(err)
	}

	none, next, err := fb.Page(context.Background(), "", time.Time{})
	if err != nil || len(none) != 0 || next != kostGroup || len(*calls) != 0 {
		t.Fatalf("first page = %+v, %q, %v after %d calls; want no items, the first group next, and no actor run", none, next, err, len(*calls))
	}
	first, next, err := fb.Page(context.Background(), next, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	second, last, err := fb.Page(context.Background(), next, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	if first[0].ID != "a" || second[0].ID != "b" || last != "" || len(*calls) != 2 || (*calls)[1].Body["startUrls"].([]any)[0].(map[string]any)["url"] != "https://www.facebook.com/groups/kontrakanjakarta" {
		t.Errorf("pages = %+v / %+v, final cursor %q", first, second, last)
	}
}

func TestPageCursorNamesItsGroupWhenGroupsAreReordered(t *testing.T) {
	srv, calls := fakeApify(t, 200, `[]`, `[]`)
	kontrakan := "https://www.facebook.com/groups/kontrakanjakarta"
	before, err := social.NewFacebook(srv.URL, "t", []string{kostGroup, kontrakan}, 5)
	if err != nil {
		t.Fatal(err)
	}
	_, next, err := before.Page(context.Background(), "", time.Time{})
	if err != nil || next != kostGroup {
		t.Fatalf("first cursor = %q, %v; want the first group's url", next, err)
	}
	if _, next, err = before.Page(context.Background(), next, time.Time{}); err != nil {
		t.Fatal(err)
	}

	after, err := social.NewFacebook(srv.URL, "t", []string{"https://www.facebook.com/groups/new", kostGroup, kontrakan}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := after.Page(context.Background(), next, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := (*calls)[1].Body["startUrls"].([]any)[0].(map[string]any)["url"]; got != kontrakan {
		t.Errorf("cursor %q ran %v after reordering, want %s", next, got, kontrakan)
	}
}

func TestPageFailsWhenTheGroupReturnsOnlyErrors(t *testing.T) {
	srv, _ := fakeApify(t, 200, `[{"url": "https://www.facebook.com/groups/infokostjakarta", "error": "Login required"}]`)
	fb, err := social.NewFacebook(srv.URL, "t", []string{kostGroup}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := fb.Page(context.Background(), kostGroup, time.Time{}); err == nil || !strings.Contains(err.Error(), "Login required") {
		t.Errorf("error = %v, want the group's error so its last fetch stays", err)
	}
}

func TestPageReportsApifyErrorsWithoutTheToken(t *testing.T) {
	srv, _ := fakeApify(t, 401, `{"error": {"type": "user-or-token-not-found", "message": "User was not found or authentication token is not valid"}}`)
	fb, err := social.NewFacebook(srv.URL, "apify_api_secret", []string{kostGroup}, 5)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = fb.Page(context.Background(), kostGroup, time.Time{})

	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "token is not valid") || strings.Contains(err.Error(), "apify_api_secret") {
		t.Errorf("error = %v, want the 401 with apify's message and no token", err)
	}
}

func TestNewFacebookRefusesMissingSettings(t *testing.T) {
	for name, args := range map[string]struct {
		token  string
		groups []string
		posts  int
	}{
		"no token":  {"", []string{kostGroup}, 5},
		"no groups": {"t", nil, 5},
		"no posts":  {"t", []string{kostGroup}, 0},
		"empty url": {"t", []string{" "}, 5},
		"repeated":  {"t", []string{kostGroup, kostGroup}, 5},
	} {
		if _, err := social.NewFacebook("https://api.apify.com", args.token, args.groups, args.posts); err == nil {
			t.Errorf("%s: NewFacebook succeeded, want error", name)
		}
	}
}
