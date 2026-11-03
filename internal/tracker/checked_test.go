package tracker_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

func TestSkipKeepsANumberOutOfTheInboxEvenWhenItPostsAgain(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	skipped := h.list(t, "081111111111", tracker.Kost, 1_200_000)
	kept := h.list(t, "082222222222", tracker.Kost, 0)

	if err := h.tracker.Skip(context.Background(), skipped); err != nil {
		t.Fatal(err)
	}
	h.list(t, "081111111111", tracker.Kontrakan, 0)

	inBudget, unknown := h.inbox(t, 1_300_000)
	if len(inBudget) != 0 || !slices.Equal(unknown, []string{kept.String()}) {
		t.Errorf("inbox = %v in budget, %v unknown price; want only %s", inBudget, unknown, kept)
	}
}

func TestSkipRefusesANumberOutsideTheInbox(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	contact := h.enqueue(t, "081111111111", tracker.Kost)
	chatted := h.list(t, "082222222222", tracker.Kost, 0)
	if err := h.tracker.RecordKnownChats(ctx, []tracker.Phone{chatted}); err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		phone tracker.Phone
		want  error
	}{
		"no listing": {phone(t, "083333333333"), tracker.ErrNotInInbox},
		"contact":    {contact, tracker.ErrAlreadyContacted},
		"known chat": {chatted, tracker.ErrAlreadyContacted},
	} {
		if err := h.tracker.Skip(ctx, tc.phone); !errors.Is(err, tc.want) {
			t.Errorf("%s: Skip = %v, want %v", name, err, tc.want)
		}
	}
}
