package tracker_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

var wib = time.FixedZone("WIB", 7*60*60)

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	c.now = c.now.Add(d)
	return ctx.Err()
}

func at(day, hour, minute int) time.Time {
	return time.Date(2026, time.November, day, hour, minute, 0, 0, wib)
}

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "tracker.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func openTracker(t *testing.T, db *sql.DB, clock *fakeClock) *tracker.Tracker {
	t.Helper()
	tr, err := tracker.Open(context.Background(), db, clock)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func phone(t *testing.T, raw string) tracker.Phone {
	t.Helper()
	p, err := tracker.ParsePhone(raw)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type fakeWhatsApp struct {
	clock    *fakeClock
	notOnWA  map[tracker.Phone]bool
	calls    []string
	sent     []string
	sendErr  error
	sequence int
}

func newFakeWhatsApp(clock *fakeClock) *fakeWhatsApp {
	return &fakeWhatsApp{clock: clock, notOnWA: map[tracker.Phone]bool{}}
}

func (f *fakeWhatsApp) IsOnWhatsApp(_ context.Context, p tracker.Phone) (bool, error) {
	return !f.notOnWA[p], nil
}

func (f *fakeWhatsApp) Typing(_ context.Context, p tracker.Phone) error {
	f.calls = append(f.calls, "typing "+p.String())
	return nil
}

func (f *fakeWhatsApp) SendText(_ context.Context, p tracker.Phone, text string) (string, time.Time, error) {
	if f.sendErr != nil {
		return "", time.Time{}, f.sendErr
	}
	f.calls = append(f.calls, "send "+p.String())
	f.sent = append(f.sent, p.String()+": "+text)
	f.sequence++
	return fmt.Sprintf("out-%d", f.sequence), f.clock.Now(), nil
}

type fakeNotifier struct {
	texts []string
}

func (f *fakeNotifier) Notify(_ context.Context, text string) error {
	f.texts = append(f.texts, text)
	return nil
}

func testPolicy() tracker.Policy {
	return tracker.Policy{
		DailyCap:     20,
		GapMin:       60 * time.Second,
		GapMax:       180 * time.Second,
		TypingMin:    0,
		TypingMax:    0,
		SendFrom:     8,
		SendUntil:    20,
		RemindEvery:  30 * time.Minute,
		RemindFrom:   8,
		RemindUntil:  21,
		PollInterval: 30 * time.Second,
	}
}

type harness struct {
	tracker  *tracker.Tracker
	runner   *tracker.Runner
	clock    *fakeClock
	whatsapp *fakeWhatsApp
	notifier *fakeNotifier
}

func newHarness(t *testing.T, now time.Time, policy tracker.Policy) *harness {
	t.Helper()
	clock := &fakeClock{now: now}
	tr := openTracker(t, openDB(t), clock)
	wa := newFakeWhatsApp(clock)
	n := &fakeNotifier{}
	r, err := tracker.NewRunner(tr, wa, n, policy)
	if err != nil {
		t.Fatal(err)
	}
	return &harness{tracker: tr, runner: r, clock: clock, whatsapp: wa, notifier: n}
}

func (h *harness) enqueue(t *testing.T, raw string, ht tracker.HouseType) tracker.Phone {
	t.Helper()
	p := phone(t, raw)
	ctx := context.Background()
	if err := h.tracker.AddListing(ctx, tracker.Listing{Phone: p, Source: "manual", HouseType: ht}); err != nil {
		t.Fatal(err)
	}
	if err := h.tracker.Approve(ctx, p); err != nil {
		t.Fatal(err)
	}
	return p
}

func (h *harness) sendNext(t *testing.T) time.Time {
	t.Helper()
	next, err := h.runner.SendNext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func (h *harness) restart(t *testing.T) {
	t.Helper()
	r, err := tracker.NewRunner(h.tracker, h.whatsapp, h.notifier, testPolicy())
	if err != nil {
		t.Fatal(err)
	}
	h.runner = r
}
