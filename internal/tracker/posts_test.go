package tracker_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"house-tracker/internal/tracker"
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
	return tracker.SourceItem{ID: id, Post: &tracker.Post{Text: text, URL: "https://facebook.com/" + id, HouseType: tracker.Kost}}
}

func (h *harness) curateWith(t *testing.T, items []tracker.SourceItem, c tracker.Classifier) tracker.CurationReport {
	t.Helper()
	report, err := h.tracker.Curate(context.Background(), &fakeSource{name: "fb", items: items, pageSize: 50}, 50, c)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestPostsWithoutAPhoneNeverReachTheClassifier(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	c := &fakeClassifier{reply: offer}

	report := h.curateWith(t, []tracker.SourceItem{textItem("a", "kost putri dekat stasiun, DM aja"), textItem("b", "harga 1,2jt hubungi admin")}, c)

	if len(c.batches) != 0 || report.New != 2 || report.Listings != 0 {
		t.Errorf("batches = %v, report = %+v; want no classifier call, 2 new, 0 listings", c.batches, report)
	}
}

func TestPostsWithPhonesGoToTheClassifierTenAtATime(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	var items []tracker.SourceItem
	for n := range 23 {
		items = append(items, textItem(fmt.Sprintf("p%d", n), fmt.Sprintf("kost tebet WA 0812-3400-%04d", n)))
	}
	c := &fakeClassifier{reply: offer}

	report := h.curateWith(t, items, c)

	if !slices.Equal(c.batches, []int{10, 10, 3}) || report.Listings != 23 {
		t.Errorf("batches = %v, listings = %d; want 10, 10, 3 and 23", c.batches, report.Listings)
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
		return tracker.Classification{Kind: tracker.KindOffer, HouseType: tracker.Kontrakan, Price: &tracker.Price{Min: 1_300_000}, Area: "Tebet", OwnerPhone: owner}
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
	if l.Phone != owner || l.HouseType != tracker.Kontrakan || l.Price.Min != 1_300_000 || l.Area != "Tebet" || l.URL != "https://facebook.com/offer" || l.Source != "fb" {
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
