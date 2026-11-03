package dashboard_test

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/yeremi777/house-tracker/internal/dashboard"
	"github.com/yeremi777/house-tracker/internal/tracker"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }
func (c *clock) Sleep(ctx context.Context, d time.Duration) error {
	c.now = c.now.Add(d)
	return ctx.Err()
}

func setup(t *testing.T) (*tracker.Tracker, *httptest.Server) {
	t.Helper()
	tr, srv, _, _ := setupCurated(t)
	return tr, srv
}

// told hands each notification to the test as it is sent.
type told chan string

func (c told) Notify(_ context.Context, text string) error {
	c <- text
	return nil
}

type facebookItem struct{ oneItem }

func (*facebookItem) Name() string { return "facebook" }

// setupCurated serves a dashboard whose curator offers facebook from one listing post, and maps without its key.
func setupCurated(t *testing.T) (*tracker.Tracker, *httptest.Server, *tracker.Curator, told) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	tr, err := tracker.Open(context.Background(), db, &clock{now: time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := tracker.ParsePhone("081299998888")
	fb := &facebookItem{oneItem{item: tracker.SourceItem{ID: "fb1", Listing: &tracker.Listing{Phone: p, HouseType: tracker.Kost, Price: 1_000_000}}}}
	tell := make(told, 4)
	cur, err := tracker.NewCurator(context.Background(), tr, []tracker.CuratorSource{
		{Name: "facebook", Source: fb},
		{Name: "maps", Unavailable: "GOOGLE_PLACES_API_KEY is not set"},
	}, map[string]int{"facebook": 5}, 72*time.Hour, nil, tell)
	if err != nil {
		t.Fatal(err)
	}
	h, err := dashboard.New(tr, 1_300_000, cur)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return tr, srv, cur, tell
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func post(t *testing.T, srv *httptest.Server, path string, form url.Values) *http.Response {
	t.Helper()
	resp, err := noRedirect.PostForm(srv.URL+path, form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func get(t *testing.T, srv *httptest.Server, path string) string {
	t.Helper()
	return html.UnescapeString(getRaw(t, srv, path))
}

func getRaw(t *testing.T, srv *httptest.Server, path string) string {
	t.Helper()
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d: %s", path, resp.StatusCode, body)
	}
	return string(body)
}

// section returns the HTML of the element with the given id, up to its closing </section>.
func section(page, id string) string {
	start := strings.Index(page, `id="`+id+`"`)
	if start < 0 {
		return ""
	}
	end := strings.Index(page[start:], "</section>")
	return page[start : start+end]
}

func addManual(t *testing.T, srv *httptest.Server, phone, houseType, price string) {
	t.Helper()
	resp := post(t, srv, "/listings", url.Values{"phone": {phone}, "house_type": {houseType}, "price": {price}, "note": {"spanduk di gang"}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /listings %s = %d, want 303", phone, resp.StatusCode)
	}
}

func TestManualListingsLandInTheInboxByBudget(t *testing.T) {
	_, srv := setup(t)
	addManual(t, srv, "0811-1111-1111", "kost", "1.200.000")
	addManual(t, srv, "082222222222", "kontrakan", "")
	addManual(t, srv, "083333333333", "kost", "1,5jt")

	page := get(t, srv, "/")
	inBudget, unknown := section(page, "in-budget"), section(page, "unknown-price")
	if !strings.Contains(inBudget, "+6281111111111") || !strings.Contains(inBudget, "Rp 1.200.000") || !strings.Contains(inBudget, "spanduk di gang") {
		t.Errorf("in-budget section misses the 1.2jt listing:\n%s", inBudget)
	}
	if !strings.Contains(unknown, "+6282222222222") {
		t.Errorf("unknown-price section misses the unpriced listing:\n%s", unknown)
	}
	if strings.Contains(page, "+6283333333333") {
		t.Error("the 1.5jt listing shows under a 1.3jt budget")
	}

	if higher := section(get(t, srv, "/?budget=1600000"), "in-budget"); !strings.Contains(higher, "+6283333333333") || !strings.Contains(higher, "Rp 1.500.000") {
		t.Errorf("with budget 1.6jt the 1.5jt listing is missing:\n%s", higher)
	}
}

func TestManualListingRejectsBadInputWithAMessage(t *testing.T) {
	_, srv := setup(t)
	for name, form := range map[string]url.Values{
		"bad phone": {"phone": {"021555"}, "house_type": {"kost"}},
		"bad type":  {"phone": {"081234567890"}, "house_type": {"rumah"}},
		"bad price": {"phone": {"081234567890"}, "house_type": {"kost"}, "price": {"murah"}},
	} {
		resp, err := http.PostForm(srv.URL+"/listings", form)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), `class="error"`) {
			t.Errorf("%s: status %d, want 400 with an error message", name, resp.StatusCode)
		}
	}
}

func TestApprovingMovesNumbersToTheConversations(t *testing.T) {
	_, srv := setup(t)
	addManual(t, srv, "081111111111", "kost", "1200000")
	addManual(t, srv, "082222222222", "kost", "")

	resp := post(t, srv, "/approve", url.Values{"phone": {"+6281111111111", "+6282222222222"}, "budget": {"1300000"}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /approve = %d, want 303", resp.StatusCode)
	}

	if inbox := get(t, srv, "/"); strings.Contains(inbox, "+6281111111111") || strings.Contains(inbox, "+6282222222222") {
		t.Error("approved numbers still show in the inbox")
	}
	conversations := get(t, srv, "/conversations")
	if !strings.Contains(conversations, "+6281111111111") || !strings.Contains(conversations, "queued") {
		t.Errorf("conversations page misses the queued contact:\n%s", conversations)
	}
}

func TestConversationPageShowsMessagesAndLocations(t *testing.T) {
	tr, srv := setup(t)
	addManual(t, srv, "081234567890", "kost", "")
	post(t, srv, "/approve", url.Values{"phone": {"+6281234567890"}})
	rn, err := tracker.NewRunner(tr, nil, notifier{}, policy())
	if err != nil {
		t.Fatal(err)
	}
	p, _ := tracker.ParsePhone("081234567890")
	m := tracker.Message{ID: "in-1", Phone: p, Direction: tracker.Incoming, Text: "lokasi https://maps.app.goo.gl/AbC <b>", At: time.Date(2026, 11, 3, 9, 30, 0, 0, time.UTC)}
	if err := rn.Receive(context.Background(), m); err != nil {
		t.Fatal(err)
	}

	raw := getRaw(t, srv, "/conversations/+6281234567890")
	if !strings.Contains(raw, "lokasi https://maps.app.goo.gl/AbC &lt;b&gt;") {
		t.Errorf("page misses the escaped reply:\n%s", raw)
	}
	page := html.UnescapeString(raw)
	if !strings.Contains(page, `href="https://maps.app.goo.gl/AbC"`) {
		t.Errorf("page misses the maps link:\n%s", page)
	}
}

func TestEventsStreamAChangeWhenAListingArrives(t *testing.T) {
	_, srv := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type = %q, want text/event-stream", ct)
	}

	addManual(t, srv, "081234567890", "kost", "")

	lines := bufio.NewScanner(resp.Body)
	var got []string
	for lines.Scan() {
		got = append(got, lines.Text())
		if lines.Text() == "data: +6281234567890" {
			return
		}
	}
	t.Fatalf("no change event for the listing; stream = %q, err = %v", got, lines.Err())
}

func TestListenBindsOnlyLoopbackOrPrivateAddresses(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:0", ":0", "[::]:0", "8.8.8.8:8080", "localhost:0", "garbage"} {
		if l, err := dashboard.Listen(addr); err == nil {
			l.Close()
			t.Errorf("Listen(%q) succeeded, want refusal", addr)
		}
	}
	if l, err := dashboard.Listen("10.255.255.1:0"); err == nil {
		l.Close()
	} else if strings.Contains(err.Error(), "must be") {
		t.Errorf("Listen refused a private address: %v", err)
	}
	l, err := dashboard.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if !strings.HasPrefix(l.Addr().String(), "127.0.0.1:") {
		t.Errorf("bound %s, want 127.0.0.1", l.Addr())
	}
}

type notifier struct{}

func (notifier) Notify(context.Context, string) error { return nil }

func policy() tracker.Policy {
	return tracker.Policy{DailyCap: 20, GapMin: time.Minute, GapMax: 3 * time.Minute, SendFrom: 8, SendUntil: 20, PollInterval: 30 * time.Second}
}

func linkOnly(t *testing.T, tr *tracker.Tracker, id, text string, price int64) {
	t.Helper()
	src := &oneItem{item: tracker.SourceItem{ID: id, Post: &tracker.Post{Text: text, URL: "https://threads.com/t/" + id}}}
	c := classifyAs{tracker.Classification{Kind: tracker.KindOffer, Price: price, Area: "Kuningan"}}
	if _, err := tr.Curate(context.Background(), src, 5, 72*time.Hour, c); err != nil {
		t.Fatal(err)
	}
}

type oneItem struct{ item tracker.SourceItem }

func (o *oneItem) Name() string { return "threads" }
func (o *oneItem) Page(context.Context, string, time.Time) ([]tracker.SourceItem, string, error) {
	return []tracker.SourceItem{o.item}, "", nil
}

type classifyAs struct{ c tracker.Classification }

func (a classifyAs) Classify(_ context.Context, posts []tracker.PostToClassify) ([]tracker.Classification, error) {
	out := make([]tracker.Classification, len(posts))
	for i := range out {
		out[i] = a.c
	}
	return out, nil
}

func TestInboxListsLinkOnlyListingsWithTheirPostUntilDone(t *testing.T) {
	tr, srv := setup(t)
	linkOnly(t, tr, "abc", "kosan kuningan 1,2jt dm ya", 1_200_000)

	page := get(t, srv, "/")
	links := section(page, "link-only")
	if !strings.Contains(links, `href="https://threads.com/t/abc"`) || !strings.Contains(links, "Rp 1.200.000") || !strings.Contains(links, "Kuningan") {
		t.Fatalf("link-only section misses the post:\n%s", links)
	}
	id := regexp.MustCompile(`action="/link-only/(\d+)/done"`).FindStringSubmatch(links)
	if id == nil {
		t.Fatalf("no done form in:\n%s", links)
	}

	if resp := post(t, srv, "/link-only/"+id[1]+"/done", url.Values{"budget": {"1300000"}}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST done = %d, want 303", resp.StatusCode)
	}
	if strings.Contains(get(t, srv, "/"), "threads.com/t/abc") {
		t.Error("the listing still shows after done")
	}
}

func TestListingsShowTheirPostLink(t *testing.T) {
	tr, srv := setup(t)
	src := &oneItem{item: tracker.SourceItem{ID: "p1", Post: &tracker.Post{Text: "kost tebet WA 0812 3456 7890", URL: "https://facebook.com/groups/1/posts/p1"}}}
	if _, err := tr.Curate(context.Background(), src, 5, 72*time.Hour, classifyAs{tracker.Classification{Kind: tracker.KindOffer}}); err != nil {
		t.Fatal(err)
	}

	if inbox := section(get(t, srv, "/"), "unknown-price"); !strings.Contains(inbox, `href="https://facebook.com/groups/1/posts/p1"`) {
		t.Errorf("inbox entry misses the post link:\n%s", inbox)
	}
	post(t, srv, "/approve", url.Values{"phone": {"+6281234567890"}})
	if page := get(t, srv, "/conversations/+6281234567890"); !strings.Contains(page, `href="https://facebook.com/groups/1/posts/p1"`) {
		t.Errorf("conversation page misses the post link:\n%s", page)
	}
}

func TestConversationsMarkContactsYouChattedByHand(t *testing.T) {
	tr, srv := setup(t)
	addManual(t, srv, "081234567890", "kost", "")
	rn, err := tracker.NewRunner(tr, nil, notifier{}, policy())
	if err != nil {
		t.Fatal(err)
	}
	p, _ := tracker.ParsePhone("081234567890")
	if err := rn.Receive(context.Background(), tracker.Message{ID: "phone-1", Phone: p, Direction: tracker.Outgoing, Text: "halo pak", At: time.Date(2026, 11, 3, 9, 30, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}

	if page := get(t, srv, "/conversations"); !strings.Contains(page, "+6281234567890") || !strings.Contains(page, "by you") {
		t.Errorf("conversations page misses the contact chatted by hand:\n%s", page)
	}
}

func TestSkipMovesANumberToCheckedAndUndoBringsItBack(t *testing.T) {
	_, srv := setup(t)
	addManual(t, srv, "081111111111", "kost", "1200000")
	addManual(t, srv, "082222222222", "kost", "")

	if resp := post(t, srv, "/skip", url.Values{"phone": {"+6281111111111"}, "budget": {"1300000"}}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /skip = %d, want 303", resp.StatusCode)
	}
	if inbox := get(t, srv, "/"); strings.Contains(inbox, "+6281111111111") || !strings.Contains(inbox, "+6282222222222") {
		t.Errorf("inbox after skip shows the skipped number or lost the other:\n%s", inbox)
	}
	skipped := section(get(t, srv, "/checked"), "skipped")
	if !strings.Contains(skipped, "+6281111111111") || !strings.Contains(skipped, "Rp 1.200.000") {
		t.Fatalf("checked misses the skipped number:\n%s", skipped)
	}

	if resp := post(t, srv, "/checked/undo", url.Values{"unskip": {"+6281111111111"}}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /checked/undo = %d, want 303", resp.StatusCode)
	}
	if !strings.Contains(section(get(t, srv, "/"), "in-budget"), "+6281111111111") {
		t.Error("the number is not back in the inbox after undo")
	}
	if strings.Contains(section(get(t, srv, "/checked"), "skipped"), "+6281111111111") {
		t.Error("the number still shows on checked after undo")
	}
}

func TestDoneLinkOnlyShowsOnCheckedAndUndoReopensIt(t *testing.T) {
	tr, srv := setup(t)
	linkOnly(t, tr, "abc", "kosan kuningan 1,2jt dm ya", 1_200_000)
	id := regexp.MustCompile(`action="/link-only/(\d+)/done"`).FindStringSubmatch(get(t, srv, "/"))[1]
	post(t, srv, "/link-only/"+id+"/done", nil)

	done := section(get(t, srv, "/checked"), "done")
	if !strings.Contains(done, `href="https://threads.com/t/abc"`) || !strings.Contains(done, `name="reopen" value="`+id+`"`) {
		t.Fatalf("checked misses the done post with its undo:\n%s", done)
	}
	if resp := post(t, srv, "/checked/undo", url.Values{"reopen": {id}}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /checked/undo = %d, want 303", resp.StatusCode)
	}
	if !strings.Contains(section(get(t, srv, "/"), "link-only"), "threads.com/t/abc") {
		t.Error("the post is not back under No WhatsApp number after undo")
	}
}

func TestDeleteSelectedRemovesOnlyCheckedItems(t *testing.T) {
	tr, srv := setup(t)
	addManual(t, srv, "081111111111", "kost", "")
	addManual(t, srv, "082222222222", "kost", "")
	linkOnly(t, tr, "abc", "kosan kuningan dm ya", 0)
	id := regexp.MustCompile(`action="/link-only/(\d+)/done"`).FindStringSubmatch(get(t, srv, "/"))[1]
	post(t, srv, "/link-only/"+id+"/done", nil)
	post(t, srv, "/skip", url.Values{"phone": {"+6281111111111"}})

	resp, err := http.PostForm(srv.URL+"/checked/delete", url.Values{"phone": {"+6282222222222"}})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), `class="error"`) {
		t.Errorf("deleting a number in the inbox: status %d, want 400 with an error message", resp.StatusCode)
	}
	if !strings.Contains(get(t, srv, "/"), "+6282222222222") {
		t.Fatal("a refused delete removed the inbox number")
	}

	if resp := post(t, srv, "/checked/delete", url.Values{"phone": {"+6281111111111"}, "listing": {id}}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /checked/delete = %d, want 303", resp.StatusCode)
	}
	checked := get(t, srv, "/checked")
	if strings.Contains(checked, "+6281111111111") || strings.Contains(checked, "threads.com/t/abc") {
		t.Errorf("checked still shows deleted items:\n%s", checked)
	}
	if inbox := get(t, srv, "/"); strings.Contains(inbox, "+6281111111111") || strings.Contains(inbox, "threads.com/t/abc") {
		t.Errorf("deleted items came back to the inbox:\n%s", inbox)
	}
}

func TestAnotherSiteCannotPostToTheDashboard(t *testing.T) {
	_, srv := setup(t)
	addManual(t, srv, "081111111111", "kost", "")
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/approve", strings.NewReader("phone=%2B6281111111111"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site POST /approve = %d, want 403", resp.StatusCode)
	}
	if !strings.Contains(section(get(t, srv, "/"), "unknown-price"), "+6281111111111") {
		t.Error("a cross-site POST approved the number")
	}
}

func TestEveryPageLinksEverySectionAndMarksItsOwn(t *testing.T) {
	_, srv := setup(t)
	pages := []string{"/", "/checked", "/conversations", "/curation", "/listings/new"}
	for _, path := range pages {
		current := path
		page := get(t, srv, path)
		if !regexp.MustCompile(`<a href="/"[^>]*class="brand"[^>]*>House Tracker</a>`).MatchString(page) {
			t.Errorf("%s: the brand does not link to the inbox", path)
		}
		start, end := strings.Index(page, "<nav>"), strings.Index(page, "</nav>")
		if start < 0 || end < start {
			t.Fatalf("%s has no nav", path)
		}
		nav := page[start:end]
		for _, href := range pages {
			link := regexp.MustCompile(`<a href="` + regexp.QuoteMeta(href) + `"[^>]*>`).FindString(nav)
			if link == "" {
				t.Errorf("%s has no link to %s", path, href)
				continue
			}
			if marked := strings.Contains(link, `aria-current="page"`); marked != (href == current) {
				t.Errorf("%s: link to %s marked current = %v", path, href, marked)
			}
		}
	}
}

func TestListenWhenUpWaitsForAnAddressThatIsNotUp(t *testing.T) {
	const down = "10.255.255.1:0"
	if l, err := dashboard.Listen(down); err == nil {
		l.Close()
		t.Skipf("%s is up on this machine", down)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if l, err := dashboard.ListenWhenUp(ctx, down, 10*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		if l != nil {
			l.Close()
		}
		t.Fatalf("ListenWhenUp(%q) = %v, want it to wait until the context ends", down, err)
	}

	if _, err := dashboard.ListenWhenUp(context.Background(), "8.8.8.8:8080", time.Hour); err == nil || errors.Is(err, context.Canceled) {
		t.Errorf("ListenWhenUp on a public IP = %v, want the refusal at once", err)
	}
	l, err := dashboard.ListenWhenUp(context.Background(), "127.0.0.1:0", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
}

func TestWhereNamesWhoCanOpenAnAddress(t *testing.T) {
	for addr, want := range map[string]string{
		"127.0.0.1:8080":  "the local machine",
		"10.10.0.39:8080": "other devices over the VPN",
	} {
		a, err := net.ResolveTCPAddr("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		if got := dashboard.Where(a); got != want {
			t.Errorf("Where(%s) = %q, want %q", addr, got, want)
		}
	}
}

func TestCurationPageSwitchesSourcesAndCuratesNow(t *testing.T) {
	_, srv, _, tell := setupCurated(t)
	page := get(t, srv, "/curation")
	if !strings.Contains(section(page, "sources"), "facebook") || !strings.Contains(page, "GOOGLE_PLACES_API_KEY is not set") || !strings.Contains(page, "No curation since the tracker started") {
		t.Fatalf("curation page misses the sources or the status:\n%s", page)
	}

	for _, refused := range []struct {
		path string
		form url.Values
		want string
	}{
		{"/curation/run", nil, "Every source is off"},
		{"/curation/switch", url.Values{"source": {"maps"}, "on": {"true"}}, "GOOGLE_PLACES_API_KEY"},
	} {
		resp := post(t, srv, refused.path, refused.form)
		where := resp.Header.Get("Location")
		if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(where, "/curation?problem=") {
			t.Errorf("refused POST %s = %d to %q, want a redirect back to the curation page", refused.path, resp.StatusCode, where)
			continue
		}
		if page := get(t, srv, where); !strings.Contains(page, `class="error"`) || !strings.Contains(page, refused.want) {
			t.Errorf("after a refused POST %s the page misses %q", refused.path, refused.want)
		}
	}
	if resp := post(t, srv, "/curation/switch", url.Values{"source": {"facebook"}, "on": {"true"}}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /curation/switch = %d, want 303", resp.StatusCode)
	}
	if !strings.Contains(section(get(t, srv, "/curation"), "sources"), `name="on" value="false"`) {
		t.Error("facebook does not offer to switch off after switching on")
	}

	if resp := post(t, srv, "/curation/run", nil); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /curation/run = %d, want 303", resp.StatusCode)
	}
	select {
	case <-tell:
	case <-time.After(5 * time.Second):
		t.Fatal("no curation summary within 5s")
	}
	if status := section(get(t, srv, "/curation"), "status"); !strings.Contains(status, "facebook</span>: 1 fetched, 1 new, 1 listings") {
		t.Errorf("status misses the facebook run:\n%s", status)
	}
	if !strings.Contains(section(get(t, srv, "/"), "in-budget"), "+6281299998888") {
		t.Error("the curated listing is not in the inbox")
	}
}

func TestASwitchFromTelegramReachesTheCurationPageLive(t *testing.T) {
	_, srv, cur, _ := setupCurated(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewScanner(resp.Body)
	lines.Scan()

	if err := cur.Switch(context.Background(), "facebook", true); err != nil {
		t.Fatal(err)
	}
	for lines.Scan() {
		if lines.Text() == "event: change" {
			if !strings.Contains(getRaw(t, srv, "/curation"), `name="on" value="false"`) {
				t.Error("the curation page does not show facebook on")
			}
			if !strings.Contains(getRaw(t, srv, "/curation"), `liveChanges(swapMain, swapMain)`) {
				t.Error("the curation page does not listen for changes")
			}
			return
		}
	}
	t.Fatalf("no change event after the switch: %v", lines.Err())
}

func TestInboxSectionsShowFiveCardsAPage(t *testing.T) {
	_, srv := setup(t)
	for i := range 7 {
		addManual(t, srv, fmt.Sprintf("08111111110%d", i), "kost", "1000000")
	}
	addManual(t, srv, "082222222222", "kost", "")
	count := func(html string) int { return strings.Count(html, `name="phone"`) }

	first := get(t, srv, "/?budget=1300000")
	inBudget := section(first, "in-budget")
	if count(inBudget) != 5 || !strings.Contains(inBudget, "In budget (7)") || !strings.Contains(inBudget, "1–5 of 7") {
		t.Errorf("first page of in budget shows %d numbers:\n%s", count(inBudget), inBudget)
	}
	next := regexp.MustCompile(`href="(\?[^"]*in_budget=2[^"]*)">Next`).FindStringSubmatch(inBudget)
	if next == nil {
		t.Fatalf("no Next link in:\n%s", inBudget)
	}
	if !strings.Contains(next[1], "budget=1300000") || !strings.HasSuffix(next[1], "#in-budget") {
		t.Errorf("Next link %q drops the budget or does not return to its section", next[1])
	}
	if count(section(first, "unknown-price")) != 1 {
		t.Error("price unknown lost its number")
	}

	second := section(get(t, srv, "/"+html.UnescapeString(next[1])), "in-budget")
	if count(second) != 2 || !strings.Contains(second, "6–7 of 7") || !strings.Contains(second, ">‹ Previous<") || strings.Contains(second, ">Next ›<") {
		t.Errorf("second page of in budget:\n%s", second)
	}
	if past := section(get(t, srv, "/?in_budget=9"), "in-budget"); count(past) != 2 {
		t.Errorf("a page past the end shows %d numbers, want the last page's 2", count(past))
	}
}

func TestCheckedSectionsShowFiveCardsAPage(t *testing.T) {
	_, srv := setup(t)
	for i := range 6 {
		phone := fmt.Sprintf("08111111110%d", i)
		addManual(t, srv, phone, "kost", "")
		post(t, srv, "/skip", url.Values{"phone": {"+62" + phone[1:]}})
	}
	skipped := section(get(t, srv, "/checked"), "skipped")
	if n := strings.Count(skipped, `name="phone"`); n != 5 || !strings.Contains(skipped, "Skipped numbers (6)") || !strings.Contains(skipped, "checked_skipped=2#skipped") {
		t.Errorf("first page of skipped shows %d numbers:\n%s", n, skipped)
	}
}
