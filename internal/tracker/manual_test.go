package tracker_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

func (h *harness) contact(t *testing.T, p tracker.Phone) (tracker.ContactSummary, bool) {
	t.Helper()
	all, err := h.tracker.Contacts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(c tracker.ContactSummary) bool { return c.Phone == p })
	if i < 0 {
		return tracker.ContactSummary{}, false
	}
	return all[i], true
}

func TestChattingALandlordByHandMakesThemATrackedContact(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.list(t, "081234567890", tracker.Kontrakan, 1_200_000)

	h.receive(t, tracker.Message{ID: "phone-1", Phone: p, Direction: tracker.Outgoing, Text: "halo pak, kontrakannya masih ada?", At: at(3, 9, 5)})

	c, ok := h.contact(t, p)
	if !ok || c.ReachedBy != tracker.ReachedByYou || c.Status != tracker.StatusSent || c.HouseType != tracker.Kontrakan {
		t.Fatalf("contact = %+v (found %v), want a sent kontrakan Contact reached by you", c, ok)
	}
	if inBudget, unknown := h.inbox(t, 1_300_000); len(inBudget)+len(unknown) != 0 {
		t.Errorf("inbox = %v %v, want the number out of the Inbox", inBudget, unknown)
	}

	h.receive(t, reply(p, "in-1", "masih ada", at(3, 9, 20)))
	if want := []string{"+6281234567890 replied:\nmasih ada\nhttps://wa.me/6281234567890"}; !slices.Equal(h.notifier.texts, want) {
		t.Errorf("alerts = %q, want the reply alerted", h.notifier.texts)
	}
	if w := h.waiting(t); len(w) != 1 || w[0].Phone != p {
		t.Errorf("waiting = %v, want the landlord", w)
	}
}

func TestALandlordWhoWritesFirstIsTrackedToo(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.list(t, "081234567890", tracker.Kost, 0)

	h.receive(t, reply(p, "in-1", "mas, kamarnya masih kosong", at(3, 9, 5)))

	if c, ok := h.contact(t, p); !ok || c.ReachedBy != tracker.ReachedByYou {
		t.Errorf("contact = %+v (found %v), want a Contact reached by you", c, ok)
	}
	if len(h.notifier.texts) != 1 {
		t.Errorf("alerts = %q, want the message alerted", h.notifier.texts)
	}
}

func TestChatsWithNumbersWithoutAListingStayUntracked(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	friend := phone(t, "081234567890")

	h.receive(t, tracker.Message{ID: "phone-1", Phone: friend, Direction: tracker.Outgoing, Text: "makan yuk", At: at(3, 9, 5)})

	if c, ok := h.contact(t, friend); ok {
		t.Errorf("contact = %+v, want no Contact for a number without a Listing", c)
	}
}

func TestKnownChatsWithAListingBecomeTrackedContacts(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	landlord := phone(t, "081111111111")
	friend := phone(t, "082222222222")
	queued := h.enqueue(t, "083333333333", tracker.Kost)
	if err := h.tracker.RecordKnownChats(ctx, []tracker.Phone{landlord, friend, queued}); err != nil {
		t.Fatal(err)
	}
	h.clock.now = h.clock.now.Add(time.Hour)
	h.curateWith(t, []tracker.SourceItem{textItem("post", "kost tebet 1jt WA 0811 1111 1111")}, &fakeClassifier{reply: offer})

	tracked, err := h.tracker.TrackKnownLandlords(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if tracked != 1 {
		t.Errorf("tracked %d, want only the landlord", tracked)
	}
	if c, ok := h.contact(t, landlord); !ok || c.ReachedBy != tracker.ReachedByYou || c.Status != tracker.StatusSent {
		t.Errorf("landlord = %+v (found %v), want a sent Contact reached by you", c, ok)
	}
	if _, ok := h.contact(t, friend); ok {
		t.Error("the friend became a Contact")
	}
	if c, _ := h.contact(t, queued); c.ReachedBy != tracker.ReachedByTracker || c.Status != tracker.StatusQueued {
		t.Errorf("queued contact = %+v, want it unchanged", c)
	}
	if again, err := h.tracker.TrackKnownLandlords(ctx); err != nil || again != 0 {
		t.Errorf("second pass = %d, %v; want nothing new", again, err)
	}
}

func TestAddingAListingForANumberYouAlreadyChatTracksItAtOnce(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	p := phone(t, "081234567890")
	h.receive(t, tracker.Message{ID: "phone-1", Phone: p, Direction: tracker.Outgoing, Text: "halo pak, dapat nomor dari postingan", At: at(3, 9, 5)})
	if _, ok := h.contact(t, p); ok {
		t.Fatal("the number became a Contact before it had a Listing")
	}

	if err := h.tracker.AddListing(ctx, tracker.Listing{Phone: p, Source: "manual", HouseType: tracker.Kontrakan, Note: "dari threads"}); err != nil {
		t.Fatal(err)
	}

	c, ok := h.contact(t, p)
	if !ok || c.ReachedBy != tracker.ReachedByYou || c.HouseType != tracker.Kontrakan {
		t.Fatalf("contact = %+v (found %v), want a kontrakan Contact reached by you", c, ok)
	}
	h.receive(t, reply(p, "in-1", "iya mas", at(3, 9, 30)))
	if len(h.notifier.texts) != 1 {
		t.Errorf("alerts = %q, want the reply alerted", h.notifier.texts)
	}
}

func TestAKnownChatRecordedLaterIsTrackedAtOnceWhenItHasAListing(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.list(t, "081234567890", tracker.Kost, 1_000_000)

	if err := h.tracker.RecordKnownChats(context.Background(), []tracker.Phone{p}); err != nil {
		t.Fatal(err)
	}

	if c, ok := h.contact(t, p); !ok || c.ReachedBy != tracker.ReachedByYou {
		t.Errorf("contact = %+v (found %v), want a Contact reached by you", c, ok)
	}
}

func TestAQueuedNumberYouChatByHandIsMarkedByYou(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.enqueue(t, "081234567890", tracker.Kost)
	h.receive(t, tracker.Message{ID: "phone-1", Phone: p, Direction: tracker.Outgoing, Text: "halo pak", At: at(3, 9, 0)})

	h.sendNext(t)

	if len(h.whatsapp.sent) != 0 {
		t.Errorf("sent %q, want no Opener after your own message", h.whatsapp.sent)
	}
	if c, _ := h.contact(t, p); c.Status != tracker.StatusSent || c.ReachedBy != tracker.ReachedByYou {
		t.Errorf("contact = %+v, want sent and reached by you", c)
	}
}

func TestOpenRefusesADatabaseWithoutTheReachedByColumn(t *testing.T) {
	db := openDB(t)
	if _, err := db.Exec(`CREATE TABLE contact (phone TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '', house_type TEXT NOT NULL, status TEXT NOT NULL, queued_at INTEGER NOT NULL, opener_sent_at INTEGER, last_alerted_at INTEGER)`); err != nil {
		t.Fatal(err)
	}

	_, err := tracker.Open(context.Background(), db, &fakeClock{now: at(3, 9, 0)})

	if err == nil || !strings.Contains(err.Error(), "reached_by") || !strings.Contains(err.Error(), "ALTER TABLE contact ADD COLUMN") {
		t.Errorf("Open = %v, want an error that says how to add reached_by", err)
	}
}

func TestAChatStartedBeforeItsListingJoinsTheConversationWhenTheListingIsAdded(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := phone(t, "081234567890")
	pin := tracker.Message{ID: "in-2", Phone: p, Direction: tracker.Incoming, PushName: "Bu Sri", Location: &tracker.Coordinates{Lat: -6.2297, Lng: 106.8295}, At: at(3, 9, 10)}
	owner := tracker.Message{ID: "in-3", Phone: p, Direction: tracker.Incoming, PushName: "Bu Sri", Text: "masih ada mas, cek https://maps.app.goo.gl/AbC123xyz", At: at(3, 9, 11)}
	h.receive(t, tracker.Message{ID: "out-1", Phone: p, Direction: tracker.Outgoing, Text: "halo bu, kontrakannya masih ada?", At: at(3, 9, 5)})
	h.receive(t, pin)
	h.receive(t, owner)
	h.receive(t, owner)
	if c := h.conversation(t, p); len(c.Messages) != 0 {
		t.Fatalf("conversation before the listing = %+v, want none", c)
	}

	h.list(t, "081234567890", tracker.Kontrakan, 0)

	c := h.conversation(t, p)
	if want := []string{"halo bu, kontrakannya masih ada?", "", "masih ada mas, cek https://maps.app.goo.gl/AbC123xyz"}; !slices.Equal(bodies(c), want) {
		t.Errorf("messages = %q, want %q", bodies(c), want)
	}
	if c.Name != "Bu Sri" {
		t.Errorf("name = %q, want the owner's WhatsApp name", c.Name)
	}
	if len(c.Locations) != 2 || c.Locations[0].Coordinates == nil || *c.Locations[0].Coordinates != *pin.Location || c.Locations[1].MapsURL != "https://maps.app.goo.gl/AbC123xyz" {
		t.Errorf("locations = %+v, want the shared pin and the maps link", c.Locations)
	}
	if w := h.waiting(t); len(w) != 1 || w[0].Phone != p || !w[0].Since.Equal(at(3, 9, 10)) {
		t.Errorf("waiting = %+v, want the owner waiting since their first unanswered message", w)
	}
	if len(h.notifier.texts) != 0 {
		t.Errorf("alerts = %q, want none for messages before the listing", h.notifier.texts)
	}
}

func TestAChatStartedBeforeACuratedListingJoinsTheConversationOnTheNextMessage(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := phone(t, "081111111111")
	h.receive(t, tracker.Message{ID: "out-1", Phone: p, Direction: tracker.Outgoing, Text: "halo pak, kostnya masih ada?", At: at(3, 9, 5)})
	h.receive(t, tracker.Message{ID: "in-1", Phone: p, Direction: tracker.Incoming, PushName: "Pak Budi", Text: "ada mas", At: at(3, 9, 6)})
	h.clock.now = h.clock.now.Add(time.Hour)
	h.curateWith(t, []tracker.SourceItem{textItem("post", "kost tebet 1jt WA 0811 1111 1111")}, &fakeClassifier{reply: offer})

	h.receive(t, tracker.Message{ID: "out-2", Phone: p, Direction: tracker.Outgoing, Text: "boleh lihat besok?", At: at(3, 10, 30)})

	c := h.conversation(t, p)
	if want := []string{"halo pak, kostnya masih ada?", "ada mas", "boleh lihat besok?"}; !slices.Equal(bodies(c), want) {
		t.Errorf("messages = %q, want %q", bodies(c), want)
	}
	if c.Name != "Pak Budi" {
		t.Errorf("name = %q, want the owner's WhatsApp name", c.Name)
	}
}

func TestAMessageDeliveredAgainAfterACuratedListingStillMakesTheContact(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := phone(t, "081111111111")
	owner := tracker.Message{ID: "in-1", Phone: p, Direction: tracker.Incoming, PushName: "Pak Budi", Text: "kost masih ada", At: at(3, 9, 6)}
	h.receive(t, owner)
	h.clock.now = h.clock.now.Add(time.Hour)
	h.curateWith(t, []tracker.SourceItem{textItem("post", "kost tebet 1jt WA 0811 1111 1111")}, &fakeClassifier{reply: offer})

	h.receive(t, owner)

	if c, ok := h.contact(t, p); !ok || c.ReachedBy != tracker.ReachedByYou {
		t.Fatalf("contact = %+v (found %v), want a Contact reached by you", c, ok)
	}
	if got := bodies(h.conversation(t, p)); !slices.Equal(got, []string{"kost masih ada"}) {
		t.Errorf("messages = %q, want the message once", got)
	}
	if len(h.notifier.texts) != 0 {
		t.Errorf("alerts = %q, want none for a message from before the listing", h.notifier.texts)
	}
}
