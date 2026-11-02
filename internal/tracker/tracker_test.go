package tracker_test

import (
	"context"
	"errors"
	"testing"

	"house-tracker/internal/tracker"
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

func TestEnqueueAcceptsANumberOnlyOnce(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	tr := openTracker(t, db, &fakeClock{now: at(3, 9, 0)})
	p := phone(t, "081234567890")

	if err := tr.Enqueue(ctx, p, tracker.Kost); err != nil {
		t.Fatalf("first Enqueue: %v", err)
	}
	reopened := openTracker(t, db, &fakeClock{now: at(4, 9, 0)})
	if err := reopened.Enqueue(ctx, p, tracker.Kontrakan); !errors.Is(err, tracker.ErrAlreadyContacted) {
		t.Fatalf("second Enqueue error = %v, want ErrAlreadyContacted", err)
	}
}

func TestEnqueueRefusesANumberWithAnExistingChat(t *testing.T) {
	ctx := context.Background()
	tr := openTracker(t, openDB(t), &fakeClock{now: at(3, 9, 0)})
	p := phone(t, "081234567890")

	if err := tr.RecordKnownChats(ctx, []tracker.Phone{p}); err != nil {
		t.Fatal(err)
	}
	if err := tr.Enqueue(ctx, p, tracker.Kost); !errors.Is(err, tracker.ErrExistingChat) {
		t.Fatalf("Enqueue error = %v, want ErrExistingChat", err)
	}
}

func TestEnqueueRefusesValuesNotFromTheirParsers(t *testing.T) {
	ctx := context.Background()
	tr := openTracker(t, openDB(t), &fakeClock{now: at(3, 9, 0)})

	if err := tr.Enqueue(ctx, tracker.Phone{}, tracker.Kost); !errors.Is(err, tracker.ErrInvalidPhone) {
		t.Errorf("Enqueue(zero phone) error = %v, want ErrInvalidPhone", err)
	}
	if err := tr.Enqueue(ctx, phone(t, "081234567890"), tracker.HouseType{}); err == nil {
		t.Error("Enqueue(zero house type) succeeded, want error")
	}
}
