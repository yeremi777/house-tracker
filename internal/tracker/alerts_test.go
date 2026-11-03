package tracker_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

func TestRepliesFromBeforeStartArriveAsOneSummary(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	sari := h.enqueue(t, "081111111111", tracker.Kost)
	budi := h.enqueue(t, "082222222222", tracker.Kontrakan)
	m := reply(sari, "in-1", "masih ada", at(3, 8, 30))
	m.PushName = "Bu Sari"

	h.receive(t, m)
	h.receive(t, reply(budi, "in-2", "halo", at(3, 8, 40)))
	h.receive(t, reply(sari, "in-3", "mau lihat?", at(3, 8, 45)))
	if len(h.notifier.texts) != 0 {
		t.Fatalf("alerts before catch-up done = %q, want none", h.notifier.texts)
	}

	ctx := context.Background()
	if err := h.runner.CatchUpDone(ctx); err != nil {
		t.Fatal(err)
	}
	if err := h.runner.CatchUpDone(ctx); err != nil {
		t.Fatal(err)
	}
	h.receive(t, reply(budi, "in-4", "jadi?", at(3, 9, 5)))

	want := []string{
		"2 contacts replied while you were away:\n- Bu Sari https://wa.me/6281111111111\n- +6282222222222 https://wa.me/6282222222222",
		"+6282222222222 replied:\njadi?\nhttps://wa.me/6282222222222",
	}
	if !slices.Equal(h.notifier.texts, want) {
		t.Errorf("alerts = %q, want %q", h.notifier.texts, want)
	}
}

func TestCatchUpWithNoMissedRepliesSendsNothing(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	if err := h.runner.CatchUpDone(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.notifier.texts) != 0 {
		t.Errorf("alerts = %q, want none", h.notifier.texts)
	}
}

func (h *harness) remindAt(t *testing.T, hour, minute int) []string {
	t.Helper()
	before := len(h.notifier.texts)
	h.clock.now = at(3, hour, minute)
	if err := h.runner.Remind(context.Background()); err != nil {
		t.Fatal(err)
	}
	return h.notifier.texts[before:]
}

func TestRemindRepeatsEveryIntervalWhileWaiting(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.enqueue(t, "081234567890", tracker.Kost)
	h.clock.now = at(3, 9, 10)
	h.receive(t, reply(p, "in-1", "iya", at(3, 9, 10)))

	if got := h.remindAt(t, 9, 39); len(got) != 0 {
		t.Errorf("09:39 reminders = %q, want none", got)
	}
	want := []string{"reminder: 1 contact waiting on you\n- +6281234567890 since 09:10 https://wa.me/6281234567890"}
	if got := h.remindAt(t, 9, 40); !slices.Equal(got, want) {
		t.Errorf("09:40 reminders = %q, want %q", got, want)
	}
	if got := h.remindAt(t, 9, 55); len(got) != 0 {
		t.Errorf("09:55 reminders = %q, want none", got)
	}
	if got := h.remindAt(t, 10, 10); !slices.Equal(got, want) {
		t.Errorf("10:10 reminders = %q, want %q", got, want)
	}

	h.receive(t, tracker.Message{ID: "phone-1", Phone: p, Direction: tracker.Outgoing, Text: "besok bu", At: at(3, 10, 15)})
	if got := h.remindAt(t, 11, 0); len(got) != 0 {
		t.Errorf("after replying: reminders = %q, want none", got)
	}
}

func TestRemindStaysQuietOutsideItsWindow(t *testing.T) {
	h := newHarness(t, at(3, 20, 0), testPolicy())
	p := h.enqueue(t, "081234567890", tracker.Kost)
	h.receive(t, reply(p, "in-1", "iya", at(3, 20, 40)))

	if got := h.remindAt(t, 21, 15); len(got) != 0 {
		t.Errorf("21:15 reminders = %q, want none", got)
	}
}

func TestLoggedOutAlertsAndStops(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())

	err := h.runner.LoggedOut(context.Background())

	if !errors.Is(err, tracker.ErrLoggedOut) {
		t.Errorf("LoggedOut error = %v, want ErrLoggedOut", err)
	}
	if want := []string{"WhatsApp logged this device out. Run `tracker pair` to link it again, then `tracker run`."}; !slices.Equal(h.notifier.texts, want) {
		t.Errorf("alerts = %q, want %q", h.notifier.texts, want)
	}
}
