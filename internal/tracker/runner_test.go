package tracker_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"house-tracker/internal/tracker"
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
