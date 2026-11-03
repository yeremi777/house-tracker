package tracker

import (
	"context"
	"fmt"
)

// Checked is what the operator has handled: the Skipped numbers that are not Contacts and the done Link-only Listings.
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
	res, err := t.db.ExecContext(ctx, `DELETE FROM skipped_number WHERE phone = ?`, phone.e164)
	if err != nil {
		return fmt.Errorf("undo the skip of %s: %w", phone, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fmt.Errorf("%s is not a skipped number", phone)
	}
	t.publish(phone)
	return nil
}

// Reopen puts a done Link-only Listing back in the Inbox.
func (t *Tracker) Reopen(ctx context.Context, id int64) error {
	res, err := t.db.ExecContext(ctx, `UPDATE listing SET done_at = NULL WHERE id = ? AND phone IS NULL AND done_at IS NOT NULL`, id)
	if err != nil {
		return fmt.Errorf("reopen link-only listing %d: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fmt.Errorf("no done link-only listing %d", id)
	}
	t.publish(Phone{})
	return nil
}

// Checked lists the Skipped numbers with their Listings and the done Link-only Listings.
func (t *Tracker) Checked(ctx context.Context) (Checked, error) {
	var c Checked
	skipped, err := t.listings(ctx, `
		SELECT `+listingColumns+`
		FROM listing
		WHERE phone IN (SELECT phone FROM skipped_number) AND phone NOT IN (SELECT phone FROM contact)
		ORDER BY (SELECT skipped_at FROM skipped_number s WHERE s.phone = listing.phone) DESC, phone, discovered_at DESC, id`)
	if err != nil {
		return Checked{}, fmt.Errorf("read skipped numbers: %w", err)
	}
	for _, l := range skipped {
		if n := len(c.Skipped); n == 0 || c.Skipped[n-1].Phone != l.Phone {
			c.Skipped = append(c.Skipped, InboxEntry{Phone: l.Phone})
		}
		c.Skipped[len(c.Skipped)-1].Listings = append(c.Skipped[len(c.Skipped)-1].Listings, l)
	}
	if c.Done, err = t.listings(ctx, `
		SELECT `+listingColumns+`
		FROM listing
		WHERE phone IS NULL AND done_at IS NOT NULL
		ORDER BY done_at DESC, id DESC`); err != nil {
		return Checked{}, fmt.Errorf("read done link-only listings: %w", err)
	}
	return c, nil
}

func (t *Tracker) listings(ctx context.Context, query string, args ...any) ([]Listing, error) {
	rows, err := t.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var listings []Listing
	for rows.Next() {
		l, err := scanListing(rows)
		if err != nil {
			return nil, err
		}
		listings = append(listings, l)
	}
	return listings, rows.Err()
}

// DeleteChecked removes done Link-only Listings and every Listing of Skipped numbers; skips and Source items stay.
func (t *Tracker) DeleteChecked(ctx context.Context, phones []Phone, listingIDs []int64) error {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, p := range phones {
		var skipped bool
		if err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM skipped_number WHERE phone = ?1) AND NOT EXISTS (SELECT 1 FROM contact WHERE phone = ?1)`,
			p.e164).Scan(&skipped); err != nil {
			return fmt.Errorf("look up the skip of %s: %w", p, err)
		}
		if !skipped {
			return fmt.Errorf("%s is not a skipped number, so nothing was deleted", p)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM listing WHERE phone = ?`, p.e164); err != nil {
			return fmt.Errorf("delete the listings of %s: %w", p, err)
		}
	}
	for _, id := range listingIDs {
		res, err := tx.ExecContext(ctx, `DELETE FROM listing WHERE id = ? AND phone IS NULL AND done_at IS NOT NULL`, id)
		if err != nil {
			return fmt.Errorf("delete link-only listing %d: %w", id, err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return fmt.Errorf("no done link-only listing %d, so nothing was deleted", id)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	t.publish(Phone{})
	return nil
}
