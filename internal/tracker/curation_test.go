package tracker_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

const maxAge = 72 * time.Hour

// fakeSource serves items newest first in pages of pageSize, records every page and since it was asked for, and fails with err.
type fakeSource struct {
	name     string
	items    []tracker.SourceItem
	pageSize int
	pages    int
	sinces   map[string][]time.Time
	err      error
}

func (f *fakeSource) Name() string { return f.name }

func (f *fakeSource) Page(_ context.Context, cursor string, since time.Time) ([]tracker.SourceItem, string, error) {
	f.pages++
	if f.sinces == nil {
		f.sinces = map[string][]time.Time{}
	}
	f.sinces[cursor] = append(f.sinces[cursor], since)
	if f.err != nil {
		return nil, "", f.err
	}
	start := 0
	if cursor != "" {
		start, _ = strconv.Atoi(cursor)
	}
	end := min(start+f.pageSize, len(f.items))
	next := ""
	if end < len(f.items) {
		next = strconv.Itoa(end)
	}
	return f.items[start:end], next, nil
}

// post builds item n with a listing for a unique number, or without one when noPhone.
func post(t *testing.T, n int, noPhone bool) tracker.SourceItem {
	item := tracker.SourceItem{ID: fmt.Sprintf("p%d", n)}
	if !noPhone {
		item.Listing = &tracker.Listing{Phone: phone(t, fmt.Sprintf("0812000%05d", n)), HouseType: tracker.Kost}
	}
	return item
}

func newest(t *testing.T, from, to int) []tracker.SourceItem {
	var items []tracker.SourceItem
	for n := from; n >= to; n-- {
		items = append(items, post(t, n, false))
	}
	return items
}

func (h *harness) curate(t *testing.T, src tracker.Source, limit int) tracker.CurationReport {
	t.Helper()
	report, err := h.tracker.Curate(context.Background(), src, limit, maxAge, nil)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func (h *harness) inboxPhones(t *testing.T) []string {
	t.Helper()
	inBudget, unknown := h.inbox(t, 1_300_000)
	all := append(inBudget, unknown...)
	slices.Sort(all)
	return all
}

func TestCurationTakesNewItemsFirstThenGoesDeeper(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	src := &fakeSource{name: "fb", items: newest(t, 10, 1), pageSize: 3}

	first := h.curate(t, src, 3)
	if first.New != 3 || first.Listings != 3 || len(h.inboxPhones(t)) != 3 {
		t.Fatalf("first curation = %+v with %d inbox numbers, want 3 new listings", first, len(h.inboxPhones(t)))
	}

	src.items = append([]tracker.SourceItem{post(t, 11, false)}, src.items...)
	second := h.curate(t, src, 3)

	if second.New != 3 || second.Fetched != 6 {
		t.Errorf("second curation = %+v, want 3 new of 6 fetched (p11, then skip p10-p8, then p7-p6)", second)
	}
	var want []string
	for n := 6; n <= 11; n++ {
		want = append(want, post(t, n, false).Listing.Phone.String())
	}
	if got := h.inboxPhones(t); !slices.Equal(got, want) {
		t.Errorf("inbox = %v, want %v", got, want)
	}
}

func TestCurationStopsAtTheDepthCeiling(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	src := &fakeSource{name: "fb", items: newest(t, 30, 1), pageSize: 4}
	h.curate(t, src, 30)

	src.items = append(newest(t, 31, 31), src.items...)
	report := h.curate(t, src, 2)

	if report.Fetched != 10 || report.New != 1 {
		t.Errorf("report = %+v, want 10 fetched (5 x limit 2) and 1 new", report)
	}
}

func TestCurationRemembersItemsWithoutAPhone(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	src := &fakeSource{name: "maps", items: []tracker.SourceItem{post(t, 2, true), post(t, 1, false)}, pageSize: 5}

	first := h.curate(t, src, 5)
	second := h.curate(t, src, 5)

	if first.New != 2 || first.Listings != 1 {
		t.Errorf("first = %+v, want 2 new items, 1 listing", first)
	}
	if second.New != 0 || second.Fetched != 2 {
		t.Errorf("second = %+v, want both items skipped as seen", second)
	}
}

func TestOneNumberFromTwoSourcesIsOneInboxEntry(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	onMaps := post(t, 7, false)
	onFacebook := post(t, 7, false)
	onFacebook.Listing.Price = 2_000_000
	maps := &fakeSource{name: "maps", items: []tracker.SourceItem{onMaps}, pageSize: 5}
	fb := &fakeSource{name: "fb", items: []tracker.SourceItem{onFacebook}, pageSize: 5}

	h.curate(t, maps, 5)
	h.curate(t, fb, 5)

	in, err := h.tracker.Inbox(context.Background(), 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.UnknownPrice) != 1 || len(in.UnknownPrice[0].Listings) != 2 {
		t.Fatalf("inbox = %+v, want one number with two listings", in)
	}
	sources := []string{in.UnknownPrice[0].Listings[0].Source, in.UnknownPrice[0].Listings[1].Source}
	slices.Sort(sources)
	if !slices.Equal(sources, []string{"fb", "maps"}) {
		t.Errorf("listing sources = %v, want fb and maps", sources)
	}
}

func TestCurateRefusesANonPositiveLimit(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	if _, err := h.tracker.Curate(context.Background(), &fakeSource{name: "fb", pageSize: 1}, 0, maxAge, nil); err == nil {
		t.Error("Curate with limit 0 succeeded, want error")
	}
}

func TestCurationLeavesPostsOlderThanMaxAgeUnreadAndUnseen(t *testing.T) {
	h := newHarness(t, at(10, 9, 0), testPolicy())
	var read []string
	c := &fakeClassifier{reply: func(p tracker.PostToClassify) tracker.Classification {
		read = append(read, p.Text)
		return tracker.Classification{Kind: tracker.KindOffer}
	}}
	dated := func(id, text string, postedAt time.Time) tracker.SourceItem {
		item := textItem(id, text)
		item.Post.PostedAt = postedAt
		return item
	}
	src := &fakeSource{name: "fb", pageSize: 10, items: []tracker.SourceItem{
		dated("fresh", "fresh kost wa 081111111111", h.clock.now.Add(-time.Hour)),
		textItem("undated", "undated kost wa 082222222222"),
		dated("old", "old kost wa 083333333333", h.clock.now.Add(-73*time.Hour)),
	}}

	report, err := h.tracker.Curate(context.Background(), src, 10, maxAge, c)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(read, []string{"fresh kost wa 081111111111", "undated kost wa 082222222222"}) || report.Old != 1 || report.New != 2 {
		t.Errorf("read %q with report %+v; want the fresh and undated posts read and 1 old", read, report)
	}

	read = nil
	if _, err := h.tracker.Curate(context.Background(), src, 10, 30*24*time.Hour, c); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(read, []string{"old kost wa 083333333333"}) {
		t.Errorf("with a longer max age, read %q; want the old post, which was never marked seen", read)
	}
}

func TestEachPageAsksOnlyForPostsSinceItsLastFetchWithinMaxAge(t *testing.T) {
	h := newHarness(t, at(10, 9, 0), testPolicy())
	src := &fakeSource{name: "fb", pageSize: 2, items: newest(t, 4, 1)}
	start := h.clock.now

	h.curate(t, src, 10)
	h.clock.now = start.Add(time.Hour)
	h.curate(t, src, 10)
	h.clock.now = start.Add(5 * 24 * time.Hour)
	h.curate(t, src, 10)

	for _, cursor := range []string{"", "2"} {
		want := []time.Time{start.Add(-maxAge), start.Add(-time.Hour), h.clock.now.Add(-maxAge)}
		if got := src.sinces[cursor]; !slices.EqualFunc(got, want, time.Time.Equal) {
			t.Errorf("page %q asked since %v, want max age, then an hour before the last fetch, then max age again after 5 days", cursor, got)
		}
	}
}

func TestALastFetchStaysWhenThePageWasCutShortOrFailed(t *testing.T) {
	h := newHarness(t, at(10, 9, 0), testPolicy())
	start := h.clock.now
	cut := &fakeSource{name: "fb", pageSize: 3, items: newest(t, 3, 1)}
	h.curate(t, cut, 2)
	h.clock.now = start.Add(time.Hour)
	if report := h.curate(t, cut, 2); report.New != 1 {
		t.Errorf("second curation took %d new, want the 1 post the limit cut off", report.New)
	}
	if got := cut.sinces[""]; len(got) != 2 || !got[1].Equal(start.Add(time.Hour-maxAge)) {
		t.Errorf("after a cut page, asked since %v; want max age, not the last fetch", got)
	}

	failing := &fakeSource{name: "threads", pageSize: 3, items: newest(t, 13, 11), err: errors.New("apify down")}
	h.tracker.Curate(context.Background(), failing, 10, maxAge, nil)
	failing.err = nil
	h.clock.now = start.Add(2 * time.Hour)
	h.curate(t, failing, 10)
	if got := failing.sinces[""]; len(got) != 2 || !got[1].Equal(h.clock.now.Add(-maxAge)) {
		t.Errorf("after a failed fetch, asked since %v; want max age, not the failed fetch", got)
	}
}
