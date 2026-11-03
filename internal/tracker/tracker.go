package tracker

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrAlreadyContacted = errors.New("contact already queued or contacted")
	ErrExistingChat     = errors.New("number already has a chat with this account")
)

// Clock is the time source of the tracker.
type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

// Tracker owns Contacts, their messages, and the Queue.
type Tracker struct {
	db    *sql.DB
	clock Clock

	mu          sync.Mutex
	subscribers map[chan Phone]struct{}
}

type Direction int

const (
	Incoming Direction = iota + 1
	Outgoing
)

type Message struct {
	ID        string
	Phone     Phone
	Direction Direction
	Text      string
	Location  *Coordinates
	PushName  string
	At        time.Time
}

type Coordinates struct {
	Lat, Lng float64
}

type Location struct {
	Coordinates *Coordinates
	MapsURL     string
}

type Conversation struct {
	Phone     Phone
	Name      string
	Listings  []Listing
	Messages  []Message
	Locations []Location
}

type Waiting struct {
	Phone       Phone
	Name        string
	Since       time.Time
	lastAlerted time.Time
}

//go:embed schema.sql
var schema string

// Open applies the tracker schema to db.
func Open(ctx context.Context, db *sql.DB, clock Clock) (*Tracker, error) {
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("apply tracker schema: %w", err)
	}
	if _, err := db.ExecContext(ctx, `SELECT reached_by FROM contact LIMIT 0`); err != nil {
		return nil, fmt.Errorf("the database has no contact.reached_by column; add it with: ALTER TABLE contact ADD COLUMN reached_by TEXT NOT NULL DEFAULT 'tracker' CHECK (reached_by IN ('tracker', 'you')): %w", err)
	}
	return &Tracker{db: db, clock: clock, subscribers: map[chan Phone]struct{}{}}, nil
}

// RecordKnownChats remembers numbers that already chat with the account.
func (t *Tracker) RecordKnownChats(ctx context.Context, phones []Phone) error {
	for _, p := range phones {
		if _, err := t.db.ExecContext(ctx, `INSERT INTO known_chat (phone) VALUES (?) ON CONFLICT DO NOTHING`, p.e164); err != nil {
			return fmt.Errorf("record known chat %s: %w", p, err)
		}
	}
	_, err := t.TrackKnownLandlords(ctx)
	return err
}

func (t *Tracker) Conversation(ctx context.Context, phone Phone) (Conversation, error) {
	c := Conversation{Phone: phone}
	err := t.db.QueryRowContext(ctx, `SELECT name FROM contact WHERE phone = ?`, phone.e164).Scan(&c.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return Conversation{}, fmt.Errorf("look up contact %s: %w", phone, err)
	}
	listings, err := t.db.QueryContext(ctx,
		`SELECT `+listingColumns+` FROM listing WHERE phone = ? ORDER BY discovered_at, id`, phone.e164)
	if err != nil {
		return Conversation{}, fmt.Errorf("read listings of %s: %w", phone, err)
	}
	defer listings.Close()
	for listings.Next() {
		l, err := scanListing(listings)
		if err != nil {
			return Conversation{}, err
		}
		c.Listings = append(c.Listings, l)
	}
	if err := listings.Err(); err != nil {
		return Conversation{}, err
	}
	rows, err := t.db.QueryContext(ctx,
		`SELECT id, direction, body, at FROM message WHERE phone = ? ORDER BY at, rowid`, phone.e164)
	if err != nil {
		return Conversation{}, fmt.Errorf("read messages of %s: %w", phone, err)
	}
	defer rows.Close()
	for rows.Next() {
		m := Message{Phone: phone, Direction: Incoming}
		var (
			direction string
			atMs      int64
		)
		if err := rows.Scan(&m.ID, &direction, &m.Text, &atMs); err != nil {
			return Conversation{}, err
		}
		if direction == "out" {
			m.Direction = Outgoing
		}
		m.At = time.UnixMilli(atMs)
		c.Messages = append(c.Messages, m)
	}
	if err := rows.Err(); err != nil {
		return Conversation{}, err
	}
	locs, err := t.db.QueryContext(ctx,
		`SELECT lat, lng, maps_url FROM location WHERE phone = ? ORDER BY id`, phone.e164)
	if err != nil {
		return Conversation{}, fmt.Errorf("read locations of %s: %w", phone, err)
	}
	defer locs.Close()
	for locs.Next() {
		var (
			lat, lng sql.NullFloat64
			loc      Location
		)
		if err := locs.Scan(&lat, &lng, &loc.MapsURL); err != nil {
			return Conversation{}, err
		}
		if lat.Valid && lng.Valid {
			loc.Coordinates = &Coordinates{Lat: lat.Float64, Lng: lng.Float64}
		}
		c.Locations = append(c.Locations, loc)
	}
	return c, locs.Err()
}

// WaitingOnYou lists Contacts whose latest message came from the owner, oldest first.
func (t *Tracker) WaitingOnYou(ctx context.Context) ([]Waiting, error) {
	rows, err := t.db.QueryContext(ctx, `
		SELECT c.phone, c.name, MIN(m.at), COALESCE(c.last_alerted_at, 0)
		FROM contact c
		JOIN message m ON m.phone = c.phone AND m.direction = 'in'
		WHERE m.at > COALESCE((SELECT MAX(o.at) FROM message o WHERE o.phone = c.phone AND o.direction = 'out'), 0)
		GROUP BY c.phone
		ORDER BY MIN(m.at), c.phone`)
	if err != nil {
		return nil, fmt.Errorf("read contacts waiting on you: %w", err)
	}
	defer rows.Close()
	var waiting []Waiting
	for rows.Next() {
		var (
			w                  Waiting
			sinceMs, alertedMs int64
		)
		if err := rows.Scan(&w.Phone.e164, &w.Name, &sinceMs, &alertedMs); err != nil {
			return nil, err
		}
		w.Since = time.UnixMilli(sinceMs)
		w.lastAlerted = time.UnixMilli(alertedMs)
		waiting = append(waiting, w)
	}
	return waiting, rows.Err()
}

func (t *Tracker) setStatus(ctx context.Context, phone Phone, from, to string) error {
	res, err := t.db.ExecContext(ctx, `UPDATE contact SET status = ? WHERE phone = ? AND status = ?`, to, phone.e164, from)
	if err != nil {
		return fmt.Errorf("move %s from %s to %s: %w", phone, from, to, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return fmt.Errorf("move %s from %s to %s: contact is no longer %s", phone, from, to, from)
	}
	t.publish(phone)
	return nil
}

// hasChat reports whether the number chatted with the account before its Opener.
func (t *Tracker) hasChat(ctx context.Context, phone Phone) (bool, error) {
	var chatted bool
	err := t.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM known_chat WHERE phone = ?1) OR EXISTS (SELECT 1 FROM message WHERE phone = ?1)`,
		phone.e164).Scan(&chatted)
	if err != nil {
		return false, fmt.Errorf("look up chat history of %s: %w", phone, err)
	}
	return chatted, nil
}

func (t *Tracker) recordOpener(ctx context.Context, m Message) error {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO message (id, phone, direction, body, at) VALUES (?, ?, 'out', ?, ?)`,
		m.ID, m.Phone.e164, m.Text, m.At.UnixMilli()); err != nil {
		return fmt.Errorf("record opener to %s: %w", m.Phone, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE contact SET status = 'sent', opener_sent_at = ? WHERE phone = ? AND status = 'sending'`,
		m.At.UnixMilli(), m.Phone.e164); err != nil {
		return fmt.Errorf("mark %s sent: %w", m.Phone, err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	t.publish(m.Phone)
	return nil
}

// openersSince counts the Openers sent since a time and returns the latest Opener's time.
func (t *Tracker) openersSince(ctx context.Context, since time.Time) (int, time.Time, error) {
	var (
		count  int
		lastMs sql.NullInt64
	)
	err := t.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FILTER (WHERE opener_sent_at >= ?), MAX(opener_sent_at) FROM contact`,
		since.UnixMilli()).Scan(&count, &lastMs)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("count openers: %w", err)
	}
	if !lastMs.Valid {
		return count, time.Time{}, nil
	}
	return count, time.UnixMilli(lastMs.Int64), nil
}

func (d Direction) column() string {
	if d == Outgoing {
		return "out"
	}
	return "in"
}

// recordMessage stores a Contact's message once; a non-Contact's message only marks a known chat.
func (t *Tracker) recordMessage(ctx context.Context, m Message) (name string, isNew bool, err error) {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT name FROM contact WHERE phone = ?`, m.Phone.e164).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := contactByYou(ctx, tx, m.Phone, t.clock.Now()); err != nil {
			return "", false, err
		}
		var isContact bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM contact WHERE phone = ?)`, m.Phone.e164).Scan(&isContact); err != nil {
			return "", false, fmt.Errorf("look up contact %s: %w", m.Phone, err)
		}
		if !isContact {
			if _, err := tx.ExecContext(ctx, `INSERT INTO known_chat (phone) VALUES (?) ON CONFLICT DO NOTHING`, m.Phone.e164); err != nil {
				return "", false, fmt.Errorf("record known chat %s: %w", m.Phone, err)
			}
			return "", false, tx.Commit()
		}
	} else if err != nil {
		return "", false, fmt.Errorf("look up contact %s: %w", m.Phone, err)
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO message (id, phone, direction, body, at) VALUES (?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
		m.ID, m.Phone.e164, m.Direction.column(), m.Text, m.At.UnixMilli())
	if err != nil {
		return "", false, fmt.Errorf("record message %s: %w", m.ID, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return name, false, err
	}
	for _, loc := range locationsIn(m) {
		var lat, lng sql.NullFloat64
		if loc.Coordinates != nil {
			lat = sql.NullFloat64{Float64: loc.Coordinates.Lat, Valid: true}
			lng = sql.NullFloat64{Float64: loc.Coordinates.Lng, Valid: true}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO location (phone, message_id, lat, lng, maps_url) VALUES (?, ?, ?, ?, ?)`,
			m.Phone.e164, m.ID, lat, lng, loc.MapsURL); err != nil {
			return "", false, fmt.Errorf("record location of %s: %w", m.ID, err)
		}
	}
	if name == "" && m.Direction == Incoming && m.PushName != "" {
		name = m.PushName
		if _, err := tx.ExecContext(ctx, `UPDATE contact SET name = ? WHERE phone = ?`, name, m.Phone.e164); err != nil {
			return "", false, fmt.Errorf("name contact %s: %w", m.Phone, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	t.publish(m.Phone)
	return name, true, nil
}

func (t *Tracker) markAlerted(ctx context.Context, phones []Phone, at time.Time) error {
	for _, p := range phones {
		if _, err := t.db.ExecContext(ctx, `UPDATE contact SET last_alerted_at = ? WHERE phone = ?`, at.UnixMilli(), p.e164); err != nil {
			return fmt.Errorf("mark %s alerted: %w", p, err)
		}
	}
	return nil
}

// publish notifies each subscriber of a change, dropping it for a subscriber that lags.
func (t *Tracker) publish(phone Phone) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for ch := range t.subscribers {
		select {
		case ch <- phone:
		default:
		}
	}
}

// contactByYou makes phone a Contact reached by you when it has a Listing and no Contact yet, and reports whether it did.
func contactByYou(ctx context.Context, tx *sql.Tx, phone Phone, now time.Time) (bool, error) {
	res, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO contact (phone, house_type, status, reached_by, queued_at)
		SELECT phone, house_type, 'sent', 'you', ? FROM listing WHERE phone = ? ORDER BY discovered_at, id LIMIT 1`,
		now.UnixMilli(), phone.e164)
	if err != nil {
		return false, fmt.Errorf("track %s as a contact: %w", phone, err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// markReachedByYou records that you started the chat with a queued Contact, so it needs no Opener.
func (t *Tracker) markReachedByYou(ctx context.Context, phone Phone) error {
	if _, err := t.db.ExecContext(ctx,
		`UPDATE contact SET status = 'sent', reached_by = 'you' WHERE phone = ? AND status = 'sending'`, phone.e164); err != nil {
		return fmt.Errorf("mark %s reached by you: %w", phone, err)
	}
	t.publish(phone)
	return nil
}
