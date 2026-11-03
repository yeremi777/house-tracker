package tracker_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

func TestOpenerGreetingFollowsTheWIBHourAtSendTime(t *testing.T) {
	cases := []struct {
		now       time.Time
		houseType tracker.HouseType
		want      string
	}{
		{at(3, 8, 0), tracker.Kost, "halo selamat pagi, saya mau bertanya soal kost?"},
		{at(3, 10, 59), tracker.Kontrakan, "halo selamat pagi, saya mau bertanya soal kontrakan?"},
		{at(3, 11, 0), tracker.Kost, "halo selamat siang, saya mau bertanya soal kost?"},
		{at(3, 14, 59), tracker.Kost, "halo selamat siang, saya mau bertanya soal kost?"},
		{at(3, 15, 0), tracker.Kost, "halo selamat sore, saya mau bertanya soal kost?"},
		{at(3, 17, 59), tracker.Kost, "halo selamat sore, saya mau bertanya soal kost?"},
		{at(3, 18, 0), tracker.Kontrakan, "halo selamat malam, saya mau bertanya soal kontrakan?"},
		{at(3, 9, 0).UTC(), tracker.Kost, "halo selamat pagi, saya mau bertanya soal kost?"},
	}
	for _, c := range cases {
		h := newHarness(t, c.now, testPolicy())
		p := h.enqueue(t, "081234567890", c.houseType)
		h.sendNext(t)
		if want := []string{p.String() + ": " + c.want}; !slices.Equal(h.whatsapp.sent, want) {
			t.Errorf("at %v sent %q, want %q", c.now, h.whatsapp.sent, want)
		}
	}
}

func TestOpenerGreetingUsesTheTimeAfterTyping(t *testing.T) {
	policy := testPolicy()
	policy.TypingMin, policy.TypingMax = 5*time.Second, 5*time.Second
	h := newHarness(t, at(3, 10, 59).Add(58*time.Second), policy)
	p := h.enqueue(t, "081234567890", tracker.Kost)

	h.sendNext(t)

	want := []string{"typing " + p.String(), "send " + p.String()}
	if !slices.Equal(h.whatsapp.calls, want) {
		t.Fatalf("calls = %q, want %q", h.whatsapp.calls, want)
	}
	if want := p.String() + ": halo selamat siang, saya mau bertanya soal kost?"; h.whatsapp.sent[0] != want {
		t.Errorf("sent %q, want %q", h.whatsapp.sent[0], want)
	}
}

func TestSendNextSkipsNumbersNotOnWhatsApp(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	missing := h.enqueue(t, "081111111111", tracker.Kost)
	h.clock.now = h.clock.now.Add(time.Second)
	present := h.enqueue(t, "082222222222", tracker.Kost)
	h.whatsapp.notOnWA[missing] = true

	h.sendNext(t)
	h.sendNext(t)

	want := []string{"typing " + present.String(), "send " + present.String()}
	if !slices.Equal(h.whatsapp.calls, want) {
		t.Errorf("calls = %q, want %q", h.whatsapp.calls, want)
	}
}

func TestSendNextSkipsNumbersThatStartedAChatAfterQueueing(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.enqueue(t, "081234567890", tracker.Kost)
	if err := h.tracker.RecordKnownChats(context.Background(), []tracker.Phone{p}); err != nil {
		t.Fatal(err)
	}

	h.sendNext(t)
	h.sendNext(t)

	if len(h.whatsapp.calls) != 0 {
		t.Errorf("calls = %q, want none", h.whatsapp.calls)
	}
}

func TestSendNextWithAnEmptyQueueWaitsOnePollInterval(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())

	if next := h.sendNext(t); !next.Equal(at(3, 9, 0).Add(30 * time.Second)) {
		t.Errorf("next = %v, want 09:00:30", next)
	}
}

func TestSendNextKeepsTheContactQueuedWhenSendingFails(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	p := h.enqueue(t, "081234567890", tracker.Kost)
	h.whatsapp.sendErr = errors.New("socket closed")

	if _, err := h.runner.SendNext(context.Background()); err == nil {
		t.Fatal("SendNext succeeded, want the send error")
	}
	h.whatsapp.sendErr = nil
	h.sendNext(t)

	if want := []string{p.String() + ": halo selamat pagi, saya mau bertanya soal kost?"}; !slices.Equal(h.whatsapp.sent, want) {
		t.Errorf("sent %q, want %q", h.whatsapp.sent, want)
	}
}

func TestNewRunnerRefusesAnInvalidPolicy(t *testing.T) {
	clock := &fakeClock{now: at(3, 9, 0)}
	tr := openTracker(t, openDB(t), clock)
	for name, edit := range map[string]func(*tracker.Policy){
		"zero cap":          func(p *tracker.Policy) { p.DailyCap = 0 },
		"gap min above max": func(p *tracker.Policy) { p.GapMin = 10 * time.Minute },
		"empty send window": func(p *tracker.Policy) { p.SendFrom = 20 },
		"window past 24":    func(p *tracker.Policy) { p.RemindUntil = 25 },
		"zero remind":       func(p *tracker.Policy) { p.RemindEvery = 0 },
		"zero poll":         func(p *tracker.Policy) { p.PollInterval = 0 },
	} {
		policy := testPolicy()
		edit(&policy)
		if _, err := tracker.NewRunner(tr, newFakeWhatsApp(clock), &fakeNotifier{}, policy); err == nil {
			t.Errorf("%s: NewRunner succeeded, want error", name)
		}
	}
}

func TestSendNextWaitsForTheSendWindow(t *testing.T) {
	for _, c := range []struct {
		now, want time.Time
	}{
		{at(3, 7, 30), at(3, 8, 0)},
		{at(3, 20, 0), at(4, 8, 0)},
		{at(3, 23, 59), at(4, 8, 0)},
		{at(3, 0, 30), at(3, 8, 0)},
	} {
		h := newHarness(t, c.now, testPolicy())
		h.enqueue(t, "081234567890", tracker.Kost)
		if next := h.sendNext(t); !next.Equal(c.want) {
			t.Errorf("at %v next = %v, want %v", c.now, next, c.want)
		}
		if len(h.whatsapp.sent) != 0 {
			t.Errorf("at %v sent %q, want nothing", c.now, h.whatsapp.sent)
		}
	}
}

func TestSendNextKeepsARandomGapBetweenOpeners(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	for _, raw := range []string{"081111111111", "082222222222", "083333333333", "084444444444"} {
		h.enqueue(t, raw, tracker.Kost)
	}
	for sent := 1; sent <= 4; sent++ {
		sentAt := h.clock.now
		next := h.sendNext(t)
		if gap := next.Sub(sentAt); gap < 60*time.Second || gap > 180*time.Second {
			t.Fatalf("gap after opener %d = %v, want 60s..180s", sent, gap)
		}
		h.clock.now = next.Add(-time.Second)
		if again := h.sendNext(t); !again.Equal(next) || len(h.whatsapp.sent) != sent {
			t.Fatalf("one second early: next = %v, sent %d; want %v and %d", again, len(h.whatsapp.sent), next, sent)
		}
		h.clock.now = next
	}
}

func TestSendNextKeepsTheGapAcrossARestart(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	h.enqueue(t, "081111111111", tracker.Kost)
	h.enqueue(t, "082222222222", tracker.Kost)
	h.sendNext(t)

	h.restart(t)
	h.clock.now = at(3, 9, 0).Add(59 * time.Second)
	next := h.sendNext(t)

	if len(h.whatsapp.sent) != 1 {
		t.Errorf("sent %d openers within the minimum gap after restart, want 1", len(h.whatsapp.sent))
	}
	if next.Before(at(3, 9, 1)) {
		t.Errorf("next = %v, want at or after 09:01", next)
	}
}

func TestSendNextStopsAtTheDailyCapUntilTomorrowsWindow(t *testing.T) {
	policy := testPolicy()
	policy.DailyCap = 2
	h := newHarness(t, at(3, 19, 0), policy)
	for _, raw := range []string{"081111111111", "082222222222", "083333333333"} {
		h.enqueue(t, raw, tracker.Kost)
	}

	h.clock.now = h.sendNext(t)
	if next := h.sendNext(t); !next.Equal(at(4, 8, 0)) {
		t.Fatalf("after the capped opener: next = %v, want tomorrow 08:00", next)
	}
	h.clock.now = at(3, 19, 30)
	if next := h.sendNext(t); !next.Equal(at(4, 8, 0)) || len(h.whatsapp.sent) != 2 {
		t.Fatalf("at 19:30: next = %v, sent %d; want tomorrow 08:00 and 2", next, len(h.whatsapp.sent))
	}

	h.clock.now = at(4, 8, 0)
	h.sendNext(t)
	if len(h.whatsapp.sent) != 3 {
		t.Errorf("next morning sent %d, want 3", len(h.whatsapp.sent))
	}
}

// stopDuringTyping is a clock whose first Sleep, the typing pause, cancels the run, as Ctrl+C would.
type stopDuringTyping struct {
	fakeClock
	cancel context.CancelFunc
}

func (c *stopDuringTyping) Sleep(ctx context.Context, d time.Duration) error {
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
		return context.Canceled
	}
	return c.fakeClock.Sleep(ctx, d)
}

func TestStoppingDuringTypingKeepsTheContactQueued(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	clock := &stopDuringTyping{fakeClock: fakeClock{now: at(3, 9, 0)}, cancel: cancel}
	tr, err := tracker.Open(context.Background(), openDB(t), clock)
	if err != nil {
		t.Fatal(err)
	}
	wa := newFakeWhatsApp(&clock.fakeClock)
	r, err := tracker.NewRunner(tr, wa, &fakeNotifier{}, testPolicy())
	if err != nil {
		t.Fatal(err)
	}
	p := phone(t, "081234567890")
	if err := tr.AddListing(context.Background(), tracker.Listing{Phone: p, Source: "manual", HouseType: tracker.Kost}); err != nil {
		t.Fatal(err)
	}
	if err := tr.Approve(context.Background(), p); err != nil {
		t.Fatal(err)
	}

	if _, err := r.SendNext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("SendNext during the stop = %v, want context.Canceled", err)
	}
	if _, err := r.SendNext(context.Background()); err != nil {
		t.Fatal(err)
	}

	if want := []string{p.String() + ": halo selamat pagi, saya mau bertanya soal kost?"}; !slices.Equal(wa.sent, want) {
		t.Errorf("after restarting sent %q, want the Opener the stop interrupted", wa.sent)
	}
}
