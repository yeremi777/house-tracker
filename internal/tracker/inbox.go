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

// Price is a monthly rent in rupiah; Max is zero for a single price.
type Price struct {
	Min, Max int64
}

// Listing is one advertised rental found on a Source.
type Listing struct {
	Phone        Phone
	Source       string
	HouseType    HouseType
	Price        *Price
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

// LinkOnlyListing is a Listing without a WhatsApp number, followed up by hand through its post link.
type LinkOnlyListing struct {
	ID int64
	Listing
}

type Inbox struct {
	InBudget     []InboxEntry
	UnknownPrice []InboxEntry
	LinkOnly     []LinkOnlyListing
}

type Status string

const (
	StatusQueued       Status = "queued"
	StatusSending      Status = "sending"
	StatusSent         Status = "sent"
	StatusNotOnWA      Status = "not_on_wa"
	StatusExistingChat Status = "skipped_existing_chat"
)

// ContactSummary is one Contact as the conversation list shows it.
type ContactSummary struct {
	Phone        Phone
	Name         string
	HouseType    HouseType
	Status       Status
	LastActivity time.Time
	WaitingOnYou bool
}

// AddListing records a Listing; its number shows in the Inbox until approved.
func (t *Tracker) AddListing(ctx context.Context, l Listing) error {
	if err := insertListing(ctx, t.db, l, t.clock.Now()); err != nil {
		return err
	}
	t.publish(l.Phone)
	return nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertListing(ctx context.Context, db execer, l Listing, now time.Time) error {
	switch {
	case l.Phone == (Phone{}):
		return ErrInvalidPhone
	case l.Source == "":
		return errors.New("listing source is required")
	case l.HouseType == (HouseType{}):
		return errors.New("listing house type is required")
	case l.Price != nil && (l.Price.Min <= 0 || (l.Price.Max != 0 && l.Price.Max < l.Price.Min)):
		return fmt.Errorf("listing price %+v must be positive with max at or above min", *l.Price)
	}
	var priceMin, priceMax sql.NullInt64
	if l.Price != nil {
		priceMin = sql.NullInt64{Int64: l.Price.Min, Valid: true}
		priceMax = sql.NullInt64{Int64: l.Price.Max, Valid: l.Price.Max != 0}
	}
	_, err := db.ExecContext(ctx,
		`INSERT INTO listing (phone, source, house_type, price_min, price_max, area, note, url, discovered_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.Phone.e164, l.Source, l.HouseType.name, priceMin, priceMax, l.Area, l.Note, l.URL, now.UnixMilli())
	if err != nil {
		return fmt.Errorf("add listing for %s: %w", l.Phone, err)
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

// Inbox lists the numbers waiting for approval against a Budget in rupiah.
// A number is in budget when any of its Listings starts at or under the Budget; otherwise it shows
// under unknown price when any Listing has no price, and is hidden when every Listing costs more.
func (t *Tracker) Inbox(ctx context.Context, budget int64) (Inbox, error) {
	if budget <= 0 {
		return Inbox{}, errors.New("budget must be positive")
	}
	rows, err := t.db.QueryContext(ctx, `
		SELECT phone, source, house_type, price_min, price_max, area, note, url, discovered_at
		FROM listing
		WHERE phone NOT IN (SELECT phone FROM contact) AND phone NOT IN (SELECT phone FROM known_chat)
		ORDER BY phone, price_min IS NULL, price_min, discovered_at DESC, id`)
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
		case cheapest != nil && cheapest.Min <= budget:
			in.InBudget = append(in.InBudget, e)
		case slices.ContainsFunc(e.Listings, func(l Listing) bool { return l.Price == nil }):
			in.UnknownPrice = append(in.UnknownPrice, e)
		}
	}
	if in.LinkOnly, err = t.linkOnlyInBudget(ctx, budget); err != nil {
		return Inbox{}, err
	}
	slices.SortStableFunc(in.InBudget, func(a, b InboxEntry) int {
		return cmp.Compare(a.Listings[0].Price.Min, b.Listings[0].Price.Min)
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

func scanListing(rows *sql.Rows) (Listing, error) {
	var (
		l                  Listing
		houseType          string
		priceMin, priceMax sql.NullInt64
		discoveredMs       int64
	)
	if err := rows.Scan(&l.Phone.e164, &l.Source, &houseType, &priceMin, &priceMax, &l.Area, &l.Note, &l.URL, &discoveredMs); err != nil {
		return Listing{}, err
	}
	ht, err := ParseHouseType(houseType)
	if err != nil {
		return Listing{}, err
	}
	l.HouseType = ht
	if priceMin.Valid {
		l.Price = &Price{Min: priceMin.Int64, Max: priceMax.Int64}
	}
	l.DiscoveredAt = time.UnixMilli(discoveredMs)
	return l, nil
}

// Contacts lists every Contact, the ones Waiting on you first, then the latest activity first.
func (t *Tracker) Contacts(ctx context.Context) ([]ContactSummary, error) {
	rows, err := t.db.QueryContext(ctx, `
		SELECT c.phone, c.name, c.house_type, c.status,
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
			lastMs    int64
		)
		if err := rows.Scan(&c.Phone.e164, &c.Name, &houseType, &status, &lastMs, &c.WaitingOnYou); err != nil {
			return nil, err
		}
		if c.HouseType, err = ParseHouseType(houseType); err != nil {
			return nil, err
		}
		c.Status = Status(status)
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

// linkOnlyInBudget lists the open Link-only Listings at or under budget, cheapest first, then the unpriced ones, newest first.
func (t *Tracker) linkOnlyInBudget(ctx context.Context, budget int64) ([]LinkOnlyListing, error) {
	rows, err := t.db.QueryContext(ctx, `
		SELECT id, source, house_type, price_min, price_max, area, note, url, discovered_at
		FROM link_listing
		WHERE done_at IS NULL AND (price_min IS NULL OR price_min <= ?)
		ORDER BY price_min IS NULL, price_min, discovered_at DESC, id DESC`, budget)
	if err != nil {
		return nil, fmt.Errorf("read link-only listings: %w", err)
	}
	defer rows.Close()
	var listings []LinkOnlyListing
	for rows.Next() {
		var (
			l                  LinkOnlyListing
			houseType          string
			priceMin, priceMax sql.NullInt64
			discoveredMs       int64
		)
		if err := rows.Scan(&l.ID, &l.Source, &houseType, &priceMin, &priceMax, &l.Area, &l.Note, &l.URL, &discoveredMs); err != nil {
			return nil, err
		}
		if l.HouseType, err = ParseHouseType(houseType); err != nil {
			return nil, err
		}
		if priceMin.Valid {
			l.Price = &Price{Min: priceMin.Int64, Max: priceMax.Int64}
		}
		l.DiscoveredAt = time.UnixMilli(discoveredMs)
		listings = append(listings, l)
	}
	return listings, rows.Err()
}

// MarkDone takes a Link-only Listing out of the Inbox once the operator has followed it up.
func (t *Tracker) MarkDone(ctx context.Context, id int64) error {
	res, err := t.db.ExecContext(ctx, `UPDATE link_listing SET done_at = ? WHERE id = ? AND done_at IS NULL`, t.clock.Now().UnixMilli(), id)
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
