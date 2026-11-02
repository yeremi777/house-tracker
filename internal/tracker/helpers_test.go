package tracker_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"house-tracker/internal/tracker"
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
