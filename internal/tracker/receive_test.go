package tracker_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

func (h *harness) receive(t *testing.T, m tracker.Message) {
	t.Helper()
	if err := h.runner.Receive(context.Background(), m); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) conversation(t *testing.T, p tracker.Phone) tracker.Conversation {
	t.Helper()
	c, err := h.tracker.Conversation(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (h *harness) waiting(t *testing.T) []tracker.Waiting {
	t.Helper()
	w, err := h.tracker.WaitingOnYou(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func reply(p tracker.Phone, id, text string, at time.Time) tracker.Message {
	return tracker.Message{ID: id, Phone: p, Direction: tracker.Incoming, Text: text, At: at}
}

func bodies(c tracker.Conversation) []string {
	var out []string
	for _, m := range c.Messages {
		out = append(out, m.Text)
	}
	return out
}

func TestReceiveStoresTheReplyAndAlertsOnce(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.enqueue(t, "081234567890", tracker.Kost)
	h.sendNext(t)
	h.clock.now = at(3, 9, 10)
	m := reply(p, "in-1", "iya masih ada mas", at(3, 9, 10))
	m.PushName = "Bu Sari"

	h.receive(t, m)
	h.receive(t, m)

	want := []string{"halo selamat pagi, saya mau bertanya soal kost?", "iya masih ada mas"}
	if got := bodies(h.conversation(t, p)); !slices.Equal(got, want) {
		t.Errorf("conversation = %q, want %q", got, want)
	}
	if want := []string{"Bu Sari replied:\niya masih ada mas\nhttps://wa.me/6281234567890"}; !slices.Equal(h.notifier.texts, want) {
		t.Errorf("alerts = %q, want %q", h.notifier.texts, want)
	}
}

func TestReceiveAlertsWithThePhoneWhenTheOwnerHasNoName(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.enqueue(t, "081234567890", tracker.Kost)

	h.receive(t, reply(p, "in-1", "kost apa ya?", at(3, 9, 5)))

	if want := []string{"+6281234567890 replied:\nkost apa ya?\nhttps://wa.me/6281234567890"}; !slices.Equal(h.notifier.texts, want) {
		t.Errorf("alerts = %q, want %q", h.notifier.texts, want)
	}
}

func TestReceiveFromANonContactOnlyRemembersTheChat(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	friend := phone(t, "081234567890")

	h.receive(t, reply(friend, "in-1", "makan yuk", at(3, 9, 5)))

	if len(h.notifier.texts) != 0 {
		t.Errorf("alerts = %q, want none", h.notifier.texts)
	}
	if got := h.conversation(t, friend).Messages; len(got) != 0 {
		t.Errorf("stored %d messages of a non-contact, want 0", len(got))
	}
	if err := h.tracker.Approve(context.Background(), friend); !errors.Is(err, tracker.ErrExistingChat) {
		t.Errorf("Approve after their message: error = %v, want ErrExistingChat", err)
	}
}

func TestWaitingOnYouFollowsWhoSpokeLast(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.enqueue(t, "081234567890", tracker.Kost)
	h.sendNext(t)
	if w := h.waiting(t); len(w) != 0 {
		t.Fatalf("after the opener: waiting = %v, want none", w)
	}

	h.receive(t, reply(p, "in-1", "iya", at(3, 9, 10)))
	h.receive(t, reply(p, "in-2", "mau survey kapan?", at(3, 9, 11)))
	if w := h.waiting(t); len(w) != 1 || w[0].Phone != p || !w[0].Since.Equal(at(3, 9, 10)) {
		t.Fatalf("after two replies: waiting = %v, want %s since 09:10", w, p)
	}

	h.receive(t, tracker.Message{ID: "phone-1", Phone: p, Direction: tracker.Outgoing, Text: "besok bisa bu", At: at(3, 9, 20)})
	if w := h.waiting(t); len(w) != 0 {
		t.Fatalf("after replying from the phone: waiting = %v, want none", w)
	}

	h.receive(t, reply(p, "in-3", "oke", at(3, 9, 30)))
	if w := h.waiting(t); len(w) != 1 || !w[0].Since.Equal(at(3, 9, 30)) {
		t.Fatalf("after a new reply: waiting = %v, want since 09:30", w)
	}
}

func TestReceiveCapturesSharedLocationsAndMapsLinks(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.enqueue(t, "081234567890", tracker.Kost)
	pin := reply(p, "in-1", "", at(3, 9, 10))
	pin.Location = &tracker.Coordinates{Lat: -6.2297, Lng: 106.8295}

	h.receive(t, pin)
	h.receive(t, reply(p, "in-2", "lokasinya di sini ya https://maps.app.goo.gl/AbC123xyz, atau (https://www.google.com/maps/place/Kost+Melati/@-6.24,106.85,17z).", at(3, 9, 11)))
	h.receive(t, reply(p, "in-3", "deket stasiun", at(3, 9, 12)))

	want := []tracker.Location{
		{Coordinates: &tracker.Coordinates{Lat: -6.2297, Lng: 106.8295}},
		{MapsURL: "https://maps.app.goo.gl/AbC123xyz"},
		{MapsURL: "https://www.google.com/maps/place/Kost+Melati/@-6.24,106.85,17z"},
	}
	got := h.conversation(t, p).Locations
	if !slices.EqualFunc(got, want, func(a, b tracker.Location) bool {
		return a.MapsURL == b.MapsURL && (a.Coordinates == nil) == (b.Coordinates == nil) && (a.Coordinates == nil || *a.Coordinates == *b.Coordinates)
	}) {
		t.Errorf("locations = %+v, want %+v", got, want)
	}
}
