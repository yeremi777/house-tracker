package tracker_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

func TestSkipKeepsANumberOutOfTheInboxEvenWhenItPostsAgain(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	skipped := h.list(t, "081111111111", tracker.Kost, 1_200_000)
	kept := h.list(t, "082222222222", tracker.Kost, 0)

	if err := h.tracker.Skip(context.Background(), skipped); err != nil {
		t.Fatal(err)
	}
	h.curateWith(t, []tracker.SourceItem{textItem("again", "kontrakan wa 081111111111")}, &fakeClassifier{reply: offer})

	inBudget, unknown := h.inbox(t, 1_300_000)
	if len(inBudget) != 0 || !slices.Equal(unknown, []string{kept.String()}) {
		t.Errorf("inbox = %v in budget, %v unknown price; want only %s", inBudget, unknown, kept)
	}
}

func TestSkipRefusesANumberOutsideTheInbox(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	contact := h.enqueue(t, "081111111111", tracker.Kost)
	chatted := h.list(t, "082222222222", tracker.Kost, 0)
	if err := h.tracker.RecordKnownChats(ctx, []tracker.Phone{chatted}); err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		phone tracker.Phone
		want  error
	}{
		"no listing": {phone(t, "083333333333"), tracker.ErrNotInInbox},
		"contact":    {contact, tracker.ErrAlreadyContacted},
		"known chat": {chatted, tracker.ErrAlreadyContacted},
	} {
		if err := h.tracker.Skip(ctx, tc.phone); !errors.Is(err, tc.want) {
			t.Errorf("%s: Skip = %v, want %v", name, err, tc.want)
		}
	}
}

func TestCheckedListsWhatWasHandledAndUndoPutsItBack(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	skipped := h.list(t, "081111111111", tracker.Kost, 1_200_000)
	h.list(t, "081111111111", tracker.Kontrakan, 0)
	offer := &fakeClassifier{reply: func(tracker.PostToClassify) tracker.Classification {
		return tracker.Classification{Kind: tracker.KindOffer}
	}}
	h.curateWith(t, []tracker.SourceItem{textItem("dm", "kost dm only")}, offer)
	in, err := h.tracker.Inbox(ctx, 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	done := in.LinkOnly[0].ID
	if err := h.tracker.MarkDone(ctx, done); err != nil {
		t.Fatal(err)
	}
	if err := h.tracker.Skip(ctx, skipped); err != nil {
		t.Fatal(err)
	}

	checked, err := h.tracker.Checked(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(checked.Skipped) != 1 || checked.Skipped[0].Phone != skipped || len(checked.Skipped[0].Listings) != 2 {
		t.Errorf("skipped = %+v, want %s with its 2 listings", checked.Skipped, skipped)
	}
	if len(checked.Done) != 1 || checked.Done[0].URL != "https://facebook.com/dm" {
		t.Errorf("done = %+v, want the dm post", checked.Done)
	}

	if err := h.tracker.Unskip(ctx, skipped); err != nil {
		t.Fatal(err)
	}
	if err := h.tracker.Reopen(ctx, done); err != nil {
		t.Fatal(err)
	}
	in, err = h.tracker.Inbox(ctx, 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.InBudget) != 1 || in.InBudget[0].Phone != skipped || len(in.InBudget[0].Listings) != 2 {
		t.Errorf("in budget after undo = %+v, want %s with its 2 listings", in.InBudget, skipped)
	}
	if len(in.LinkOnly) != 1 || in.LinkOnly[0].ID != done {
		t.Errorf("link-only after undo = %+v, want listing %d", in.LinkOnly, done)
	}
	if checked, err := h.tracker.Checked(ctx); err != nil || len(checked.Skipped)+len(checked.Done) != 0 {
		t.Errorf("checked after undo = %+v, %v; want empty", checked, err)
	}
}

func TestUndoRefusesWhatIsNotChecked(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	open := h.list(t, "081111111111", tracker.Kost, 0)
	if err := h.tracker.Unskip(ctx, open); err == nil {
		t.Error("Unskip of a number never skipped succeeded, want error")
	}
	if err := h.tracker.Reopen(ctx, 9999); err == nil {
		t.Error("Reopen of an unknown listing succeeded, want error")
	}
}

func TestDeleteCheckedRemovesOnlyCheckedListingsForGood(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	offer := &fakeClassifier{reply: func(tracker.PostToClassify) tracker.Classification {
		return tracker.Classification{Kind: tracker.KindOffer}
	}}
	items := []tracker.SourceItem{
		textItem("skip", "kost wa 081111111111"),
		textItem("keep", "kost wa 082222222222"),
		textItem("done", "kost dm for details"),
		textItem("open", "kontrakan dm me"),
	}
	h.curateWith(t, items, offer)
	skipped, kept := phone(t, "081111111111"), phone(t, "082222222222")
	in, err := h.tracker.Inbox(ctx, 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	var done, open int64
	for _, l := range in.LinkOnly {
		if l.URL == "https://facebook.com/done" {
			done = l.ID
		} else {
			open = l.ID
		}
	}
	if err := h.tracker.MarkDone(ctx, done); err != nil {
		t.Fatal(err)
	}
	if err := h.tracker.Skip(ctx, skipped); err != nil {
		t.Fatal(err)
	}

	if err := h.tracker.DeleteChecked(ctx, []tracker.Phone{skipped}, []int64{open}); err == nil {
		t.Error("deleting an open link-only listing succeeded, want error")
	}
	if err := h.tracker.DeleteChecked(ctx, []tracker.Phone{kept}, []int64{done}); err == nil {
		t.Error("deleting a number in the inbox succeeded, want error")
	}
	if checked, err := h.tracker.Checked(ctx); err != nil || len(checked.Skipped) != 1 || len(checked.Done) != 1 {
		t.Fatalf("checked after refused deletes = %+v, %v; want both still there", checked, err)
	}

	if err := h.tracker.DeleteChecked(ctx, []tracker.Phone{skipped}, []int64{done}); err != nil {
		t.Fatal(err)
	}
	h.curateWith(t, append(items, textItem("repost", "kost lagi wa 081111111111")), offer)

	checked, err := h.tracker.Checked(ctx)
	if err != nil || len(checked.Done) != 0 || len(checked.Skipped) != 1 || len(checked.Skipped[0].Listings) != 1 || checked.Skipped[0].Listings[0].URL != "https://facebook.com/repost" {
		t.Errorf("checked after delete = %+v, %v; want only the repost of the still skipped number", checked, err)
	}
	in, err = h.tracker.Inbox(ctx, 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.UnknownPrice) != 1 || in.UnknownPrice[0].Phone != kept || len(in.LinkOnly) != 1 || in.LinkOnly[0].ID != open {
		t.Errorf("inbox after delete = %+v, want only %s and link-only %d", in, kept, open)
	}
}

func TestASkippedNumberThatBecomesAContactLeavesChecked(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	p := h.list(t, "081111111111", tracker.Kost, 0)
	if err := h.tracker.Skip(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := h.tracker.Approve(ctx, p); err != nil {
		t.Fatal(err)
	}

	if checked, err := h.tracker.Checked(ctx); err != nil || len(checked.Skipped) != 0 {
		t.Errorf("checked = %+v, %v; want the contact left out", checked, err)
	}
	if err := h.tracker.DeleteChecked(ctx, []tracker.Phone{p}, nil); err == nil {
		t.Error("deleting the listings of a contact succeeded, want error")
	}
	if c, err := h.tracker.Conversation(ctx, p); err != nil || len(c.Listings) != 1 {
		t.Errorf("conversation listings = %+v, %v; want the listing kept", c.Listings, err)
	}
}

func TestASkippedNumberIsNotReadAgainByTheClassifier(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	h.curateWith(t, []tracker.SourceItem{textItem("a", "kost wa 081111111111")}, &fakeClassifier{err: errors.New("rate limited")})
	if err := h.tracker.Skip(ctx, phone(t, "081111111111")); err != nil {
		t.Fatal(err)
	}

	c := &fakeClassifier{reply: offer}
	if report, err := h.tracker.ReadUnclassified(ctx, c); err != nil || report.Read != 0 || len(c.batches) != 0 {
		t.Errorf("read %+v, %v with batches %v; want nothing sent for a skipped number", report, err, c.batches)
	}
}

func TestAddingAListingByHandUndoesASkip(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.list(t, "081111111111", tracker.Kost, 0)
	if err := h.tracker.Skip(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	h.list(t, "081111111111", tracker.Kontrakan, 0)

	if _, unknown := h.inbox(t, 1_300_000); !slices.Equal(unknown, []string{p.String()}) {
		t.Errorf("unknown price = %v, want %s back after adding it by hand", unknown, p)
	}
}
