package tracker_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

// fakeClassifier answers each post with reply(post) and records the batch sizes it was given.
type fakeClassifier struct {
	reply   func(tracker.PostToClassify) tracker.Classification
	err     error
	batches []int
}

func (f *fakeClassifier) Classify(_ context.Context, posts []tracker.PostToClassify) ([]tracker.Classification, error) {
	f.batches = append(f.batches, len(posts))
	if f.err != nil {
		return nil, f.err
	}
	out := make([]tracker.Classification, len(posts))
	for i, p := range posts {
		out[i] = f.reply(p)
	}
	return out, nil
}

func offer(p tracker.PostToClassify) tracker.Classification {
	return tracker.Classification{Kind: tracker.KindOffer}
}

func textItem(id, text string) tracker.SourceItem {
	return tracker.SourceItem{ID: id, Post: &tracker.Post{Text: text, URL: "https://facebook.com/" + id}}
}

func (h *harness) curateWith(t *testing.T, items []tracker.SourceItem, c tracker.Classifier) tracker.CurationReport {
	t.Helper()
	report, err := h.tracker.Curate(context.Background(), &fakeSource{name: "fb", items: items, pageSize: 50}, 50, maxAge, c)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestPostsWithoutTextNeverReachTheClassifier(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{reply: offer}

	report := h.curateWith(t, []tracker.SourceItem{textItem("a", ""), textItem("b", "   ")}, c)

	if len(c.batches) != 0 || report.New != 2 || report.Listings+report.LinkOnly != 0 {
		t.Errorf("batches = %v, report = %+v; want no classifier call, 2 new, nothing listed", c.batches, report)
	}
}

func TestOffersWithoutANumberBecomeLinkOnlyListings(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{reply: func(p tracker.PostToClassify) tracker.Classification {
		if strings.Contains(p.Text, "cari") {
			return tracker.Classification{Kind: tracker.KindSeeker}
		}
		return tracker.Classification{Kind: tracker.KindOffer, Price: 2_250_000, Area: "Kuningan"}
	}}
	changes, stop := h.tracker.Changes()
	defer stop()

	report := h.curateWith(t, []tracker.SourceItem{
		textItem("offer", "yg butuh kosan di daerah kuningan harga 2,250 dm ya"),
		textItem("seeker", "cari kost kuningan budget 1jt dm aku"),
	}, c)

	if len(c.batches) != 1 || c.batches[0] != 2 || report.LinkOnly != 1 || report.Listings != 0 {
		t.Fatalf("batches = %v, report = %+v; want both posts classified, one link-only listing", c.batches, report)
	}
	in, err := h.tracker.Inbox(context.Background(), 2_500_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.LinkOnly) != 1 || len(in.InBudget)+len(in.UnknownPrice) != 0 {
		t.Fatalf("inbox = %+v, want one link-only listing and no numbers", in)
	}
	l := in.LinkOnly[0]
	if l.URL != "https://facebook.com/offer" || l.Area != "Kuningan" || l.Price != 2_250_000 || l.Source != "fb" || l.HouseType != tracker.Kost || l.ID == 0 {
		t.Errorf("link-only listing = %+v", l)
	}
	select {
	case <-changes:
	default:
		t.Error("no change published for the link-only listing")
	}
}

func TestPostsGoToTheClassifierFiveAtATime(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	var items []tracker.SourceItem
	for n := range 23 {
		items = append(items, textItem(fmt.Sprintf("p%d", n), fmt.Sprintf("kost tebet WA 0812-3400-%04d", n)))
	}
	c := &fakeClassifier{reply: offer}

	report := h.curateWith(t, items, c)

	if !slices.Equal(c.batches, []int{5, 5, 5, 5, 3}) || report.Listings != 23 {
		t.Errorf("batches = %v, listings = %d; want 5, 5, 5, 5, 3 and 23", c.batches, report.Listings)
	}
}

func TestOffersBecomeListingsAndSeekerPostsAreDropped(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	owner := phone(t, "085712345678")
	c := &fakeClassifier{reply: func(p tracker.PostToClassify) tracker.Classification {
		switch {
		case strings.Contains(p.Text, "cari"):
			return tracker.Classification{Kind: tracker.KindSeeker}
		case strings.Contains(p.Text, "jual motor"):
			return tracker.Classification{Kind: tracker.KindOther}
		}
		return tracker.Classification{Kind: tracker.KindOffer, HouseType: tracker.Kontrakan, Price: 1_300_000, Area: "Tebet", OwnerPhone: owner}
	}}
	items := []tracker.SourceItem{
		textItem("offer", "kontrakan 2 kamar tebet 1,3jt/bln. admin 0812-1111-2222, pemilik 0857 1234 5678"),
		textItem("seeker", "cari kost tebet budget 1jt WA 0813-3333-4444"),
		textItem("other", "jual motor 0813-5555-6666"),
	}

	first := h.curateWith(t, items, c)
	second := h.curateWith(t, items, c)

	in, err := h.tracker.Inbox(context.Background(), 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.InBudget) != 1 || len(in.UnknownPrice) != 0 {
		t.Fatalf("inbox = %+v, want only the offer", in)
	}
	l := in.InBudget[0].Listings[0]
	if l.Phone != owner || l.HouseType != tracker.Kontrakan || l.Price != 1_300_000 || l.Area != "Tebet" || l.URL != "https://facebook.com/offer" || l.Source != "fb" {
		t.Errorf("listing = %+v, want the owner's number with the classified fields", l)
	}
	if first.New != 3 || first.Listings != 1 || second.New != 0 || len(c.batches) != 1 {
		t.Errorf("first = %+v, second = %+v, batches = %v; want seeker and other remembered, classified once", first, second, c.batches)
	}
}

func TestAnOwnerPhoneNotInThePostFallsBackToTheFirstNumber(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{reply: func(tracker.PostToClassify) tracker.Classification {
		return tracker.Classification{Kind: tracker.KindOffer, OwnerPhone: phone(t, "089999999999")}
	}}

	h.curateWith(t, []tracker.SourceItem{textItem("a", "kost murah hub 0812 3456 7890")}, c)

	if got := h.inboxPhones(t); !slices.Equal(got, []string{"+6281234567890"}) {
		t.Errorf("inbox = %v, want the number written in the post", got)
	}
}

func TestClassifierFailuresLeavePostsUnclassifiedInTheInbox(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{err: errors.New("openrouter: 429 rate limited")}

	report := h.curateWith(t, []tracker.SourceItem{textItem("a", "kost tebet 1jt WA +62 812-3456-7890")}, c)

	in, err := h.tracker.Inbox(context.Background(), 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	if report.New != 1 || len(in.UnknownPrice) != 1 {
		t.Fatalf("report = %+v, inbox = %+v; want the post in the unknown-price section", report, in)
	}
	l := in.UnknownPrice[0].Listings[0]
	if l.Phone.String() != "+6281234567890" || !strings.HasPrefix(l.Note, "[unclassified] ") || !strings.Contains(l.Note, "kost tebet 1jt") {
		t.Errorf("listing = %+v, want the first number and the raw text marked unclassified", l)
	}
}

func TestAPostWithoutAClassifierIsUnclassified(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())

	h.curateWith(t, []tracker.SourceItem{textItem("a", "kost WA 081234567890")}, nil)

	if got := h.inboxPhones(t); !slices.Equal(got, []string{"+6281234567890"}) {
		t.Errorf("inbox = %v, want the unclassified post", got)
	}
}

func TestPhonesAreFoundInTheWaysPostsWriteThem(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{reply: offer}
	items := []tracker.SourceItem{
		textItem("a", "WA 0812 3456 7890 15 menit ke stasiun"),
		textItem("b", "hub: +62 857-1111-2222."),
		textItem("c", "wa.me/6281333334444 ready"),
		textItem("d", "CP 0813.5555.6666/0813.5555.6666"),
	}

	h.curateWith(t, items, c)

	want := []string{"+6281234567890", "+6281333334444", "+6281355556666", "+6285711112222"}
	if got := h.inboxPhones(t); !slices.Equal(got, want) {
		t.Errorf("inbox = %v, want %v", got, want)
	}
}

func TestLinkOnlyListingsFollowTheBudgetUntilDone(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	prices := map[string]int64{"cheap": 1_000_000, "dear": 3_000_000, "unpriced": 0}
	c := &fakeClassifier{reply: func(p tracker.PostToClassify) tracker.Classification {
		return tracker.Classification{Kind: tracker.KindOffer, Price: prices[strings.Fields(p.Text)[0]]}
	}}
	h.curateWith(t, []tracker.SourceItem{textItem("u", "unpriced kost dm"), textItem("d", "dear kost dm"), textItem("c", "cheap kost dm")}, c)
	ctx := context.Background()

	in, err := h.tracker.Inbox(ctx, 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, l := range in.LinkOnly {
		urls = append(urls, l.URL)
	}
	if want := []string{"https://facebook.com/c", "https://facebook.com/u"}; !slices.Equal(urls, want) {
		t.Fatalf("link-only = %v, want the in-budget one, then the unpriced one, and the dear one hidden", urls)
	}

	if err := h.tracker.MarkDone(ctx, in.LinkOnly[0].ID); err != nil {
		t.Fatal(err)
	}
	after, err := h.tracker.Inbox(ctx, 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.LinkOnly) != 1 || after.LinkOnly[0].URL != "https://facebook.com/u" {
		t.Errorf("after done = %+v, want only the unpriced one", after.LinkOnly)
	}
	if err := h.tracker.MarkDone(ctx, 9999); err == nil {
		t.Error("MarkDone of an unknown listing succeeded, want error")
	}
}

func TestUnreadPostsWithoutANumberAreLinkOnlyAndUnclassified(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{err: errors.New("openrouter: 429 rate limited")}

	h.curateWith(t, []tracker.SourceItem{textItem("a", "kost tebet dm ya")}, c)

	in, err := h.tracker.Inbox(context.Background(), 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.LinkOnly) != 1 || !strings.HasPrefix(in.LinkOnly[0].Note, "[unclassified] ") {
		t.Errorf("link-only = %+v, want the post marked unclassified", in.LinkOnly)
	}
}

func TestConversationShowsTheContactsListings(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	h.curateWith(t, []tracker.SourceItem{textItem("post", "kost tebet WA 0812 3456 7890")}, &fakeClassifier{reply: offer})
	p := phone(t, "081234567890")
	if err := h.tracker.Approve(context.Background(), p); err != nil {
		t.Fatal(err)
	}

	c := h.conversation(t, p)

	if len(c.Listings) != 1 || c.Listings[0].URL != "https://facebook.com/post" {
		t.Errorf("listings = %+v, want the post with its link", c.Listings)
	}
}

func TestThePostDecidesKostOrKontrakanWithKostWhenUnclear(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{reply: func(p tracker.PostToClassify) tracker.Classification {
		if strings.Contains(p.Text, "kontrakan") {
			return tracker.Classification{Kind: tracker.KindOffer, HouseType: tracker.Kontrakan}
		}
		return tracker.Classification{Kind: tracker.KindOffer}
	}}

	h.curateWith(t, []tracker.SourceItem{
		textItem("a", "kontrakan 2 kamar WA 0812 1111 2222"),
		textItem("b", "kamar kosong WA 0813 3333 4444"),
	}, c)

	in, err := h.tracker.Inbox(context.Background(), 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]tracker.HouseType{}
	for _, e := range in.UnknownPrice {
		types[e.Phone.String()] = e.Listings[0].HouseType
	}
	if types["+6281211112222"] != tracker.Kontrakan || types["+6281333334444"] != tracker.Kost {
		t.Errorf("house types = %v, want kontrakan from the post and kost when the post does not say", types)
	}
}

func TestAPostFoundTwiceInOneRunIsReadOnce(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{reply: offer}
	same := textItem("dup", "kost tebet WA 0812 3456 7890")

	report := h.curateWith(t, []tracker.SourceItem{same, textItem("other", "kost kuningan WA 0813 3333 4444"), same}, c)

	if !slices.Equal(c.batches, []int{2}) || report.New != 2 || report.Listings != 2 {
		t.Errorf("batches = %v, report = %+v; want the duplicate classified and counted once", c.batches, report)
	}
}

func TestUnclassifiedListingsAreReadAgain(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	h.curateWith(t, []tracker.SourceItem{
		textItem("offer", "kontrakan tebet 1,3jt WA 0812 1111 2222"),
		textItem("spam", "rental mobil plus supir WA 0813 3333 4444"),
		textItem("dm", "kost kuningan 1,1jt dm ya"),
	}, &fakeClassifier{err: errors.New("llm: context deadline exceeded")})

	failed, err := h.tracker.ReadUnclassified(ctx, &fakeClassifier{err: errors.New("llm: 429")})
	if err == nil || failed.Read != 0 {
		t.Fatalf("failed re-read = %+v, %v; want the error and nothing read", failed, err)
	}
	report, err := h.tracker.ReadUnclassified(ctx, &fakeClassifier{reply: func(p tracker.PostToClassify) tracker.Classification {
		switch {
		case strings.Contains(p.Text, "mobil"):
			return tracker.Classification{Kind: tracker.KindOther}
		case strings.Contains(p.Text, "kontrakan"):
			return tracker.Classification{Kind: tracker.KindOffer, HouseType: tracker.Kontrakan, Price: 1_300_000, Area: "Tebet"}
		}
		return tracker.Classification{Kind: tracker.KindOffer, Price: 1_100_000, Area: "Kuningan"}
	}})
	if err != nil {
		t.Fatal(err)
	}

	if report.Read != 3 || report.Kept != 2 || report.Dropped != 1 {
		t.Errorf("report = %+v, want 3 read, 2 kept, 1 dropped", report)
	}
	in, err := h.tracker.Inbox(ctx, 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.InBudget) != 1 || len(in.UnknownPrice) != 0 || len(in.LinkOnly) != 1 {
		t.Fatalf("inbox = %+v, want the offer in budget, the spam gone, and the dm post link-only", in)
	}
	l := in.InBudget[0].Listings[0]
	if l.Price != 1_300_000 || l.HouseType != tracker.Kontrakan || l.Area != "Tebet" || l.Note != "kontrakan tebet 1,3jt WA 0812 1111 2222" {
		t.Errorf("re-read listing = %+v, want the classified fields and the note without the mark", l)
	}
	if d := in.LinkOnly[0]; d.Price != 1_100_000 || strings.HasPrefix(d.Note, "[unclassified]") {
		t.Errorf("re-read link-only = %+v", d)
	}
	if again, err := h.tracker.ReadUnclassified(ctx, &fakeClassifier{reply: offer}); err != nil || again.Read != 0 {
		t.Errorf("third re-read = %+v, %v; want nothing left to read", again, err)
	}
}

func TestACrossPostedCopyIsSkippedBeforeTheClassifier(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{reply: offer}
	original := "Kost Putri TEBET 1,2jt!! 🔥 WA 0812-1111-2222 https://wa.me/6281211112222"
	copied := "kost putri tebet   1,2jt   wa 0812 1111 2222"

	first, err := h.tracker.Curate(context.Background(), &fakeSource{name: "facebook", items: []tracker.SourceItem{textItem("g1", original), textItem("g2", copied)}, pageSize: 5}, 10, maxAge, c)
	if err != nil {
		t.Fatal(err)
	}
	later, err := h.tracker.Curate(context.Background(), &fakeSource{name: "threads", items: []tracker.SourceItem{textItem("t1", copied)}, pageSize: 5}, 10, maxAge, c)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(c.batches, []int{1}) {
		t.Errorf("batches = %v, want the text classified once", c.batches)
	}
	if first.New != 1 || first.Duplicates != 1 || later.New != 0 || later.Duplicates != 1 {
		t.Errorf("reports = %+v and %+v, want each copy counted as a duplicate, not as new", first, later)
	}
	in, err := h.tracker.Inbox(context.Background(), 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.UnknownPrice) != 1 || len(in.UnknownPrice[0].Listings) != 1 {
		t.Errorf("inbox = %+v, want one Listing", in)
	}
	again, err := h.tracker.Curate(context.Background(), &fakeSource{name: "facebook", items: []tracker.SourceItem{textItem("g2", copied)}, pageSize: 5}, 10, maxAge, c)
	if err != nil || again.New+again.Duplicates != 0 {
		t.Errorf("rerun = %+v, %v; want the copy remembered as seen", again, err)
	}
}

func TestAnEditedRepostOfTheSameOfferAddsNoSecondListing(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{reply: func(p tracker.PostToClassify) tracker.Classification {
		price := int64(1_200_000)
		if strings.Contains(p.Text, "kontrakan") {
			price = 2_000_000
		}
		return tracker.Classification{Kind: tracker.KindOffer, Price: price}
	}}

	report := h.curateWith(t, []tracker.SourceItem{
		textItem("a", "kost tebet sisa 2 kamar 1,2jt WA 0812 1111 2222"),
		textItem("b", "kost tebet sisa 1 kamar 1,2jt WA 0812 1111 2222"),
		textItem("c", "kontrakan tebet 2jt WA 0812 1111 2222"),
	}, c)

	if report.Listings != 2 || report.Duplicates != 1 {
		t.Errorf("report = %+v, want 2 listings and the edited repost as a duplicate", report)
	}
	in, err := h.tracker.Inbox(context.Background(), 3_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.InBudget) != 1 || len(in.InBudget[0].Listings) != 2 {
		t.Errorf("inbox = %+v, want one number with the kost and the kontrakan", in)
	}
}

func TestCopiesDoNotUseUpTheLimit(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{reply: offer}
	items := []tracker.SourceItem{
		textItem("a", "kost satu WA 0812 1111 2222"),
		textItem("b", "kost satu WA 0812 1111 2222"),
		textItem("c", "kost dua WA 0813 3333 4444"),
	}

	report, err := h.tracker.Curate(context.Background(), &fakeSource{name: "facebook", items: items, pageSize: 5}, 2, maxAge, c)
	if err != nil {
		t.Fatal(err)
	}

	if report.New != 2 || report.Duplicates != 1 || report.Listings != 2 {
		t.Errorf("report = %+v, want both distinct posts read within a limit of 2", report)
	}
}
