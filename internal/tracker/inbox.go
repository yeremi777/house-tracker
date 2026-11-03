package tracker

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

var ErrNotInInbox = errors.New("number has no listing waiting in the inbox")

// Listing is one advertised rental; a zero Phone makes it Link-only, and Price is monthly rupiah, 0 when unknown.
type Listing struct {
	ID           int64
	Phone        Phone
	Source       string
	HouseType    HouseType
	Price        int64
	Area         string
	Note         string
	URL          string
	DiscoveredAt time.Time
}

// InboxEntry is one number waiting for approval, with its Listings cheapest first.
type InboxEntry struct {
	Phone    Phone
	Listings []Listing
}

type Inbox struct {
	InBudget     []InboxEntry
	UnknownPrice []InboxEntry
	LinkOnly     []Listing
}

type Status string

const (
	StatusQueued  Status = "queued"
	StatusSending Status = "sending"
	StatusSent    Status = "sent"
	StatusNotOnWA Status = "not_on_wa"
)

// ReachedBy says who started the chat with a Contact.
type ReachedBy string

const (
	ReachedByTracker ReachedBy = "tracker"
	ReachedByYou     ReachedBy = "you"
)

// ContactSummary is one Contact as the conversation list shows it.
type ContactSummary struct {
	Phone        Phone
	Name         string
	HouseType    HouseType
	Status       Status
	ReachedBy    ReachedBy
	LastActivity time.Time
	WaitingOnYou bool
}

// AddListing records a Listing added by hand; a number you already chat with becomes a Contact reached by you at once,
// any other waits in the Inbox, a Skipped number included.
func (t *Tracker) AddListing(ctx context.Context, l Listing) error {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := insertListing(ctx, tx, l, "", t.clock.Now()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM skipped_number WHERE phone = ?`, l.Phone.e164); err != nil {
		return fmt.Errorf("undo the skip of %s: %w", l.Phone, err)
	}
	var chatted bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM known_chat WHERE phone = ?)`, l.Phone.e164).Scan(&chatted); err != nil {
		return fmt.Errorf("look up chat history of %s: %w", l.Phone, err)
	}
	if chatted {
		if _, err := contactByYou(ctx, tx, l.Phone, t.clock.Now()); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	t.publish(l.Phone)
	return nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// insertListing stores l; externalID is the Source's post id, empty for a Listing added by hand.
func insertListing(ctx context.Context, db execer, l Listing, externalID string, now time.Time) error {
	switch {
	case l.Phone == (Phone{}) && l.URL == "":
		return fmt.Errorf("%w: a listing needs a number or a post link", ErrInvalidPhone)
	case l.Source == "":
		return errors.New("listing source is required")
	case l.HouseType == (HouseType{}):
		return errors.New("listing house type is required")
	case l.Price < 0:
		return fmt.Errorf("listing price %d must not be negative", l.Price)
	}
	_, err := db.ExecContext(ctx,
		`INSERT INTO listing (phone, source, external_id, house_type, price, area, note, url, discovered_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sql.NullString{String: l.Phone.e164, Valid: l.Phone != (Phone{})},
		l.Source,
		sql.NullString{String: externalID, Valid: externalID != ""},
		l.HouseType.name,
		sql.NullInt64{Int64: l.Price, Valid: l.Price > 0},
		l.Area, l.Note, l.URL, now.UnixMilli())
	if err != nil {
		return fmt.Errorf("add listing from %s: %w", l.Source, err)
	}
	return nil
}

// Approve moves a number from the Inbox to the Queue, asking about the house type of its first Listing.
func (t *Tracker) Approve(ctx context.Context, phone Phone) error {
	if phone == (Phone{}) {
		return ErrInvalidPhone
	}
	chatted, err := t.hasChat(ctx, phone)
	if err != nil {
		return err
	}
	if chatted {
		return fmt.Errorf("%w: %s", ErrExistingChat, phone)
	}
	var houseType string
	err = t.db.QueryRowContext(ctx,
		`SELECT house_type FROM listing WHERE phone = ? ORDER BY discovered_at, id LIMIT 1`, phone.e164).Scan(&houseType)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %s", ErrNotInInbox, phone)
	}
	if err != nil {
		return fmt.Errorf("read first listing of %s: %w", phone, err)
	}
	res, err := t.db.ExecContext(ctx,
		`INSERT INTO contact (phone, house_type, status, queued_at) VALUES (?, ?, 'queued', ?) ON CONFLICT (phone) DO NOTHING`,
		phone.e164, houseType, t.clock.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("queue %s: %w", phone, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fmt.Errorf("%w: %s", ErrAlreadyContacted, phone)
	}
	t.publish(phone)
	return nil
}

// Inbox lists the numbers waiting for approval: in budget, price unknown, and Link-only.
func (t *Tracker) Inbox(ctx context.Context, budget int64) (Inbox, error) {
	if budget <= 0 {
		return Inbox{}, errors.New("budget must be positive")
	}
	rows, err := t.db.QueryContext(ctx, `
		SELECT `+listingColumns+`
		FROM listing
		WHERE phone IS NOT NULL AND phone NOT IN (SELECT phone FROM contact) AND phone NOT IN (SELECT phone FROM known_chat)
			AND phone NOT IN (SELECT phone FROM skipped_number)
		ORDER BY phone, price IS NULL, price, discovered_at DESC, id`)
	if err != nil {
		return Inbox{}, fmt.Errorf("read inbox: %w", err)
	}
	defer rows.Close()
	var entries []InboxEntry
	for rows.Next() {
		l, err := scanListing(rows)
		if err != nil {
			return Inbox{}, err
		}
		if n := len(entries); n == 0 || entries[n-1].Phone != l.Phone {
			entries = append(entries, InboxEntry{Phone: l.Phone})
		}
		entries[len(entries)-1].Listings = append(entries[len(entries)-1].Listings, l)
	}
	if err := rows.Err(); err != nil {
		return Inbox{}, err
	}
	var in Inbox
	for _, e := range entries {
		cheapest := e.Listings[0].Price
		switch {
		case cheapest > 0 && cheapest <= budget:
			in.InBudget = append(in.InBudget, e)
		case slices.ContainsFunc(e.Listings, func(l Listing) bool { return l.Price == 0 }):
			in.UnknownPrice = append(in.UnknownPrice, e)
		}
	}
	if in.LinkOnly, err = t.linkOnlyInBudget(ctx, budget); err != nil {
		return Inbox{}, err
	}
	slices.SortStableFunc(in.InBudget, func(a, b InboxEntry) int {
		return cmp.Compare(a.Listings[0].Price, b.Listings[0].Price)
	})
	slices.SortStableFunc(in.UnknownPrice, func(a, b InboxEntry) int {
		return latest(b).Compare(latest(a))
	})
	return in, nil
}

func latest(e InboxEntry) time.Time {
	var at time.Time
	for _, l := range e.Listings {
		if l.DiscoveredAt.After(at) {
			at = l.DiscoveredAt
		}
	}
	return at
}

const listingColumns = "id, phone, source, house_type, price, area, note, url, discovered_at"

// scanListing reads one row selected with listingColumns.
func scanListing(rows *sql.Rows) (Listing, error) {
	var (
		l            Listing
		phone        sql.NullString
		houseType    string
		price        sql.NullInt64
		discoveredMs int64
	)
	if err := rows.Scan(&l.ID, &phone, &l.Source, &houseType, &price, &l.Area, &l.Note, &l.URL, &discoveredMs); err != nil {
		return Listing{}, err
	}
	ht, err := ParseHouseType(houseType)
	if err != nil {
		return Listing{}, err
	}
	l.Phone.e164 = phone.String
	l.HouseType = ht
	l.Price = price.Int64
	l.DiscoveredAt = time.UnixMilli(discoveredMs)
	return l, nil
}

// Contacts lists every Contact, the ones Waiting on you first, then the latest activity first.
func (t *Tracker) Contacts(ctx context.Context) ([]ContactSummary, error) {
	rows, err := t.db.QueryContext(ctx, `
		SELECT c.phone, c.name, c.house_type, c.status, c.reached_by,
			COALESCE((SELECT MAX(m.at) FROM message m WHERE m.phone = c.phone), c.queued_at) AS last_at,
			COALESCE((SELECT m.direction FROM message m WHERE m.phone = c.phone ORDER BY m.at DESC, m.rowid DESC LIMIT 1), '') = 'in' AS waiting
		FROM contact c
		ORDER BY waiting DESC, last_at DESC, c.phone`)
	if err != nil {
		return nil, fmt.Errorf("read contacts: %w", err)
	}
	defer rows.Close()
	var contacts []ContactSummary
	for rows.Next() {
		var (
			c         ContactSummary
			houseType string
			status    string
			reachedBy string
			lastMs    int64
		)
		if err := rows.Scan(&c.Phone.e164, &c.Name, &houseType, &status, &reachedBy, &lastMs, &c.WaitingOnYou); err != nil {
			return nil, err
		}
		if c.HouseType, err = ParseHouseType(houseType); err != nil {
			return nil, err
		}
		c.Status = Status(status)
		c.ReachedBy = ReachedBy(reachedBy)
		c.LastActivity = time.UnixMilli(lastMs)
		contacts = append(contacts, c)
	}
	return contacts, rows.Err()
}

// Changes streams the number of each Contact or Listing that changes until stop is called.
func (t *Tracker) Changes() (changes <-chan Phone, stop func()) {
	ch := make(chan Phone, 64)
	t.mu.Lock()
	t.subscribers[ch] = struct{}{}
	t.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			t.mu.Lock()
			delete(t.subscribers, ch)
			t.mu.Unlock()
			close(ch)
		})
	}
}

// linkOnlyInBudget lists the open Link-only Listings at or under budget, then the unpriced ones.
func (t *Tracker) linkOnlyInBudget(ctx context.Context, budget int64) ([]Listing, error) {
	listings, err := t.listings(ctx, `
		SELECT `+listingColumns+`
		FROM listing
		WHERE phone IS NULL AND done_at IS NULL AND (price IS NULL OR price <= ?)
		ORDER BY price IS NULL, price, discovered_at DESC, id DESC`, budget)
	if err != nil {
		return nil, fmt.Errorf("read link-only listings: %w", err)
	}
	return listings, nil
}

// MarkDone takes a Link-only Listing out of the Inbox once the operator has followed it up.
func (t *Tracker) MarkDone(ctx context.Context, id int64) error {
	res, err := t.db.ExecContext(ctx, `UPDATE listing SET done_at = ? WHERE id = ? AND phone IS NULL AND done_at IS NULL`, t.clock.Now().UnixMilli(), id)
	if err != nil {
		return fmt.Errorf("mark link-only listing %d done: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fmt.Errorf("no open link-only listing %d", id)
	}
	t.publish(Phone{})
	return nil
}

// TrackKnownLandlords makes every known chat whose number has a Listing a Contact reached by you, and returns how many it made.
func (t *Tracker) TrackKnownLandlords(ctx context.Context) (int, error) {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `
		SELECT k.phone FROM known_chat k
		WHERE EXISTS (SELECT 1 FROM listing l WHERE l.phone = k.phone) AND k.phone NOT IN (SELECT phone FROM contact)`)
	if err != nil {
		return 0, fmt.Errorf("read known landlords: %w", err)
	}
	var phones []Phone
	for rows.Next() {
		var p Phone
		if err := rows.Scan(&p.e164); err != nil {
			rows.Close()
			return 0, err
		}
		phones = append(phones, p)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, err
	}
	tracked := 0
	for _, p := range phones {
		added, err := contactByYou(ctx, tx, p, t.clock.Now())
		if err != nil {
			return 0, err
		}
		if added {
			tracked++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if tracked > 0 {
		t.publish(Phone{})
	}
	return tracked, nil
}
