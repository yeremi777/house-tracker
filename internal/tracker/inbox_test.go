package tracker_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

func (h *harness) list(t *testing.T, raw string, ht tracker.HouseType, price *tracker.Price) tracker.Phone {
	t.Helper()
	p := phone(t, raw)
	if err := h.tracker.AddListing(context.Background(), tracker.Listing{Phone: p, Source: "manual", HouseType: ht, Price: price}); err != nil {
		t.Fatal(err)
	}
	h.clock.now = h.clock.now.Add(time.Minute)
	return p
}

func (h *harness) inbox(t *testing.T, budget int64) (inBudget, unknown []string) {
	t.Helper()
	in, err := h.tracker.Inbox(context.Background(), budget)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range in.InBudget {
		inBudget = append(inBudget, e.Phone.String())
	}
	for _, e := range in.UnknownPrice {
		unknown = append(unknown, e.Phone.String())
	}
	return inBudget, unknown
}

func single(rupiah int64) *tracker.Price { return &tracker.Price{Min: rupiah} }

func TestInboxSortsByBudgetAndHidesWhatCostsMore(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	a := h.list(t, "081111111111", tracker.Kost, single(1_200_000))
	b := h.list(t, "082222222222", tracker.Kost, nil)
	c := h.list(t, "083333333333", tracker.Kost, single(1_500_000))
	d := h.list(t, "084444444444", tracker.Kost, &tracker.Price{Min: 1_000_000, Max: 1_500_000})
	e := h.list(t, "085555555555", tracker.Kontrakan, single(2_000_000))
	h.list(t, "085555555555", tracker.Kost, nil)

	inBudget, unknown := h.inbox(t, 1_300_000)
	if want := []string{d.String(), a.String()}; !slices.Equal(inBudget, want) {
		t.Errorf("in budget = %v, want %v", inBudget, want)
	}
	if want := []string{e.String(), b.String()}; !slices.Equal(unknown, want) {
		t.Errorf("unknown price = %v, want %v (newest first)", unknown, want)
	}

	inBudget, _ = h.inbox(t, 1_600_000)
	if want := []string{d.String(), a.String(), c.String()}; !slices.Equal(inBudget, want) {
		t.Errorf("with a higher budget, in budget = %v, want %v", inBudget, want)
	}
}

func TestApproveMovesANumberFromTheInboxToTheQueue(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.list(t, "081234567890", tracker.Kontrakan, single(1_200_000))
	h.list(t, "081234567890", tracker.Kost, single(1_100_000))
	ctx := context.Background()

	if err := h.tracker.Approve(ctx, p); err != nil {
		t.Fatal(err)
	}
	if inBudget, unknown := h.inbox(t, 1_300_000); len(inBudget)+len(unknown) != 0 {
		t.Errorf("inbox after approval = %v %v, want empty", inBudget, unknown)
	}
	if err := h.tracker.Approve(ctx, p); !errors.Is(err, tracker.ErrAlreadyContacted) {
		t.Errorf("second Approve error = %v, want ErrAlreadyContacted", err)
	}
	h.sendNext(t)
	if want := []string{p.String() + ": halo selamat pagi, saya mau bertanya soal kontrakan?"}; !slices.Equal(h.whatsapp.sent, want) {
		t.Errorf("sent %q, want the house type of the first listing: %q", h.whatsapp.sent, want)
	}
}

func TestApproveRefusesNumbersOutsideTheInbox(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	friend := h.list(t, "081234567890", tracker.Kost, single(1_000_000))
	if err := h.tracker.RecordKnownChats(ctx, []tracker.Phone{friend}); err != nil {
		t.Fatal(err)
	}

	if err := h.tracker.Approve(ctx, friend); !errors.Is(err, tracker.ErrExistingChat) {
		t.Errorf("Approve of a known chat: error = %v, want ErrExistingChat", err)
	}
	if inBudget, unknown := h.inbox(t, 1_300_000); len(inBudget)+len(unknown) != 0 {
		t.Errorf("inbox = %v %v, want the known chat hidden", inBudget, unknown)
	}
	if err := h.tracker.Approve(ctx, phone(t, "089999999999")); !errors.Is(err, tracker.ErrNotInInbox) {
		t.Errorf("Approve without a listing: error = %v, want ErrNotInInbox", err)
	}
}

func TestAddListingRefusesIncompleteListings(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := phone(t, "081234567890")
	for name, l := range map[string]tracker.Listing{
		"zero phone":      {Source: "manual", HouseType: tracker.Kost},
		"no source":       {Phone: p, HouseType: tracker.Kost},
		"no house type":   {Phone: p, Source: "manual"},
		"zero price":      {Phone: p, Source: "manual", HouseType: tracker.Kost, Price: &tracker.Price{}},
		"range below min": {Phone: p, Source: "manual", HouseType: tracker.Kost, Price: &tracker.Price{Min: 1_500_000, Max: 1_000_000}},
	} {
		if err := h.tracker.AddListing(context.Background(), l); err == nil {
			t.Errorf("%s: AddListing succeeded, want error", name)
		}
	}
	if _, err := h.tracker.Inbox(context.Background(), 0); err == nil {
		t.Error("Inbox with a zero budget succeeded, want error")
	}
}

func TestApprovedNumbersAreSentAfterARestart(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	clock := &fakeClock{now: at(3, 21, 0)}
	tr := openTracker(t, db, clock)
	p := phone(t, "081234567890")
	if err := tr.AddListing(ctx, tracker.Listing{Phone: p, Source: "manual", HouseType: tracker.Kost}); err != nil {
		t.Fatal(err)
	}
	if err := tr.Approve(ctx, p); err != nil {
		t.Fatal(err)
	}

	clock.now = at(4, 8, 0)
	restarted := openTracker(t, db, clock)
	wa := newFakeWhatsApp(clock)
	r, err := tracker.NewRunner(restarted, wa, &fakeNotifier{}, testPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.SendNext(ctx); err != nil {
		t.Fatal(err)
	}

	if want := []string{p.String() + ": halo selamat pagi, saya mau bertanya soal kost?"}; !slices.Equal(wa.sent, want) {
		t.Errorf("after restart sent %q, want %q", wa.sent, want)
	}
}
