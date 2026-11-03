package tracker_test

import (
	"context"
	"errors"
	"testing"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

func TestParseHouseType(t *testing.T) {
	for raw, want := range map[string]tracker.HouseType{"kost": tracker.Kost, "Kontrakan": tracker.Kontrakan} {
		got, err := tracker.ParseHouseType(raw)
		if err != nil || got != want {
			t.Errorf("ParseHouseType(%q) = %v, %v; want %v", raw, got, err, want)
		}
	}
	if _, err := tracker.ParseHouseType("rumah"); err == nil {
		t.Error("ParseHouseType(rumah) succeeded, want error")
	}
}

func TestApproveAcceptsANumberOnlyOnceAcrossRestarts(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	tr := openTracker(t, db, &fakeClock{now: at(3, 9, 0)})
	p := phone(t, "081234567890")
	if err := tr.AddListing(ctx, tracker.Listing{Phone: p, Source: "manual", HouseType: tracker.Kost}); err != nil {
		t.Fatal(err)
	}

	if err := tr.Approve(ctx, p); err != nil {
		t.Fatalf("first Approve: %v", err)
	}
	reopened := openTracker(t, db, &fakeClock{now: at(4, 9, 0)})
	if err := reopened.Approve(ctx, p); !errors.Is(err, tracker.ErrAlreadyContacted) {
		t.Fatalf("Approve after reopening: error = %v, want ErrAlreadyContacted", err)
	}
}

func TestApproveRefusesAZeroPhone(t *testing.T) {
	tr := openTracker(t, openDB(t), &fakeClock{now: at(3, 9, 0)})
	if err := tr.Approve(context.Background(), tracker.Phone{}); !errors.Is(err, tracker.ErrInvalidPhone) {
		t.Errorf("Approve(zero phone) error = %v, want ErrInvalidPhone", err)
	}
}
