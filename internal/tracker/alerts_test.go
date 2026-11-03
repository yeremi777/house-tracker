package tracker_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

func TestRepliesFromBeforeStartSendOneNudgeToCheckWaiting(t *testing.T) {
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
		"2 contacts replied while the tracker was off. Send /waiting to see them.",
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

func TestNoNudgeWhenEveryMissedReplyWasAnsweredFromThePhone(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	sari := h.enqueue(t, "081111111111", tracker.Kost)
	h.receive(t, reply(sari, "in-1", "masih ada", at(3, 8, 30)))
	h.receive(t, tracker.Message{ID: "out-1", Phone: sari, Direction: tracker.Outgoing, Text: "boleh lihat besok?", At: at(3, 8, 40)})

	if err := h.runner.CatchUpDone(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.notifier.texts) != 0 {
		t.Errorf("alerts = %q, want none because no one is waiting on you", h.notifier.texts)
	}
}
