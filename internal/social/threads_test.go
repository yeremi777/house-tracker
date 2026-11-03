package social_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/yeremi777/house-tracker/internal/social"
)

const kostSearch = "kost jakarta selatan"

const threadsPosts = `[
  {"id": "401", "url": "https://threads.com/t/older", "created_at": "1793679000", "text": "kost tebet 1jt WA 0812"},
  {"id": "402", "url": "https://threads.com/t/newer", "created_at": "1793680269", "text": "masih ada 1 kamar kost lenteng agung"}
]`

func TestThreadsPageSearchesOneKeywordNewestFirst(t *testing.T) {
	srv, calls := fakeApify(t, 200, threadsPosts)
	th, err := social.NewThreads(srv.URL, "apify_api_secret", []string{kostSearch}, 10)
	if err != nil {
		t.Fatal(err)
	}

	items, next, err := th.Page(context.Background(), "", time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	c := (*calls)[0]
	if c.Path != "/v2/acts/watcher.data~search-threads-by-keywords/run-sync-get-dataset-items" || c.Auth != "Bearer apify_api_secret" {
		t.Errorf("call = %s with %q", c.Path, c.Auth)
	}
	keywords := c.Body["keywords"].([]any)
	if len(keywords) != 1 || keywords[0] != "kost jakarta selatan" || c.Body["maxItemsPerKeyword"] != float64(10) || c.Body["sortByRecent"] != true {
		t.Errorf("input = %v", c.Body)
	}
	if len(items) != 2 || items[0].ID != "402" || items[1].ID != "401" || next != "" {
		t.Fatalf("items = %+v, next = %q; want 402 then 401 and no next page", items, next)
	}
	if p := items[0].Post; p == nil || p.Text != "masih ada 1 kamar kost lenteng agung" || p.URL != "https://threads.com/t/newer" || !p.PostedAt.Equal(time.Unix(1793680269, 0)) {
		t.Errorf("first item = %+v", items[0])
	}
	if th.Name() != "threads" {
		t.Errorf("name = %q, want threads", th.Name())
	}
}

func TestThreadsPageRunsOneKeywordPerPage(t *testing.T) {
	srv, calls := fakeApify(t, 200, `[{"id": "a", "text": "x"}]`, `[{"id": "b", "text": "y"}]`)
	th, err := social.NewThreads(srv.URL, "t", []string{kostSearch, "kontrakan jakarta selatan"}, 5)
	if err != nil {
		t.Fatal(err)
	}

	_, next, err := th.Page(context.Background(), "", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	second, last, err := th.Page(context.Background(), next, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	if second[0].ID != "b" || last != "" || (*calls)[1].Body["keywords"].([]any)[0] != "kontrakan jakarta selatan" {
		t.Errorf("second page = %+v, cursor %q, input %v", second, last, (*calls)[1].Body)
	}
}

func TestThreadsPageReportsApifyErrorsWithoutTheToken(t *testing.T) {
	srv, _ := fakeApify(t, 402, `{"error": {"type": "not-enough-usage-to-run-paid-actor", "message": "You have exceeded your free usage"}}`)
	th, err := social.NewThreads(srv.URL, "apify_api_secret", []string{kostSearch}, 5)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = th.Page(context.Background(), "", time.Time{})

	if err == nil || !strings.Contains(err.Error(), "402") || !strings.Contains(err.Error(), "kost jakarta selatan") || strings.Contains(err.Error(), "apify_api_secret") {
		t.Errorf("error = %v, want the 402 naming the keyword, without the token", err)
	}
}

func TestNewThreadsRefusesMissingSettings(t *testing.T) {
	for name, args := range map[string]struct {
		token    string
		keywords []string
		posts    int
	}{
		"no token":      {"", []string{kostSearch}, 5},
		"no keywords":   {"t", nil, 5},
		"no posts":      {"t", []string{kostSearch}, 0},
		"empty keyword": {"t", []string{""}, 5},
	} {
		if _, err := social.NewThreads("https://api.apify.com", args.token, args.keywords, args.posts); err == nil {
			t.Errorf("%s: NewThreads succeeded, want error", name)
		}
	}
}
