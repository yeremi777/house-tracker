package tracker_test

import (
	"context"
	"testing"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

func TestContactsListsWaitingOnYouFirstThenLatestActivity(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	quiet := h.enqueue(t, "081111111111", tracker.Kost)
	busy := h.enqueue(t, "082222222222", tracker.Kontrakan)
	waiting := h.enqueue(t, "083333333333", tracker.Kost)
	for range 3 {
		h.clock.now = h.sendNext(t)
	}
	m := reply(waiting, "in-1", "iya", h.clock.now.Add(time.Minute))
	m.PushName = "Bu Sari"
	h.receive(t, m)
	h.receive(t, tracker.Message{ID: "phone-1", Phone: busy, Direction: tracker.Outgoing, Text: "halo lagi", At: h.clock.now.Add(2 * time.Minute)})

	got, err := h.tracker.Contacts(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 3 || got[0].Phone != waiting || got[1].Phone != busy || got[2].Phone != quiet {
		t.Fatalf("order = %v, want waiting, busy, quiet", got)
	}
	if !got[0].WaitingOnYou || got[0].Name != "Bu Sari" || got[0].Status != tracker.StatusSent || got[0].HouseType != tracker.Kost {
		t.Errorf("waiting contact = %+v", got[0])
	}
	if got[1].WaitingOnYou || got[1].HouseType != tracker.Kontrakan {
		t.Errorf("busy contact = %+v", got[1])
	}
}

func TestChangesStreamsEveryChangedNumberUntilStopped(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	changes, stop := h.tracker.Changes()

	p := h.enqueue(t, "081234567890", tracker.Kost)
	h.receive(t, reply(p, "in-1", "iya", at(3, 9, 5)))

	for _, step := range []string{"listing", "approval", "reply"} {
		select {
		case got := <-changes:
			if got != p {
				t.Errorf("%s: change for %s, want %s", step, got, p)
			}
		default:
			t.Fatalf("%s: no change published", step)
		}
	}
	stop()
	if _, open := <-changes; open {
		t.Error("changes still open after stop")
	}
}
