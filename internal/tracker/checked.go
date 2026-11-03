package tracker

import (
	"context"
	"errors"
	"fmt"
)

// Checked is what the operator has handled: the Skipped numbers and the done Link-only Listings.
type Checked struct {
	Skipped []InboxEntry
	Done    []Listing
}

// Skip takes a number out of the Inbox, together with the Listings later Curations find for it.
func (t *Tracker) Skip(ctx context.Context, phone Phone) error {
	var contacted, listed bool
	err := t.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM contact WHERE phone = ?1), EXISTS (SELECT 1 FROM listing WHERE phone = ?1)`,
		phone.e164).Scan(&contacted, &listed)
	if err != nil {
		return fmt.Errorf("look up %s: %w", phone, err)
	}
	if contacted {
		return fmt.Errorf("%w: %s", ErrAlreadyContacted, phone)
	}
	if !listed {
		return fmt.Errorf("%w: %s", ErrNotInInbox, phone)
	}
	if _, err := t.db.ExecContext(ctx,
		`INSERT INTO skipped_number (phone, skipped_at) VALUES (?, ?) ON CONFLICT DO NOTHING`,
		phone.e164, t.clock.Now().UnixMilli()); err != nil {
		return fmt.Errorf("skip %s: %w", phone, err)
	}
	t.publish(phone)
	return nil
}

// Unskip puts a Skipped number back in the Inbox with all its Listings.
func (t *Tracker) Unskip(ctx context.Context, phone Phone) error {
	return errors.New("not implemented")
}

// Reopen puts a done Link-only Listing back in the Inbox.
func (t *Tracker) Reopen(ctx context.Context, id int64) error {
	return errors.New("not implemented")
}

// Checked lists the Skipped numbers with their Listings and the done Link-only Listings.
func (t *Tracker) Checked(ctx context.Context) (Checked, error) {
	return Checked{}, errors.New("not implemented")
}

// DeleteChecked removes done Link-only Listings and every Listing of Skipped numbers; skips and Source items stay.
func (t *Tracker) DeleteChecked(ctx context.Context, phones []Phone, listingIDs []int64) error {
	return errors.New("not implemented")
}
