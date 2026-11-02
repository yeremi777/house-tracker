package tracker

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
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
	Messages  []Message
	Locations []Location
}

type Waiting struct {
	Phone Phone
	Name  string
	Since time.Time
}

//go:embed schema.sql
var schema string

// Open applies the tracker schema to db.
func Open(ctx context.Context, db *sql.DB, clock Clock) (*Tracker, error) {
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("apply tracker schema: %w", err)
	}
	return &Tracker{db: db, clock: clock}, nil
}

// Enqueue puts an approved Contact in the Queue for its Opener.
func (t *Tracker) Enqueue(ctx context.Context, phone Phone, houseType HouseType) error {
	if phone == (Phone{}) {
		return ErrInvalidPhone
	}
	if houseType == (HouseType{}) {
		return errors.New("house type is required")
	}
	chatted, err := t.hasChat(ctx, phone)
	if err != nil {
		return err
	}
	if chatted {
		return fmt.Errorf("%w: %s", ErrExistingChat, phone)
	}
	res, err := t.db.ExecContext(ctx,
		`INSERT INTO contact (phone, house_type, status, queued_at) VALUES (?, ?, 'queued', ?) ON CONFLICT (phone) DO NOTHING`,
		phone.e164, houseType.name, t.clock.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("enqueue %s: %w", phone, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fmt.Errorf("%w: %s", ErrAlreadyContacted, phone)
	}
	return nil
}

// RecordKnownChats remembers numbers that already chat with the account.
func (t *Tracker) RecordKnownChats(ctx context.Context, phones []Phone) error {
	for _, p := range phones {
		if _, err := t.db.ExecContext(ctx, `INSERT INTO known_chat (phone) VALUES (?) ON CONFLICT DO NOTHING`, p.e164); err != nil {
			return fmt.Errorf("record known chat %s: %w", p, err)
		}
	}
	return nil
}

func (t *Tracker) Conversation(ctx context.Context, phone Phone) (Conversation, error) {
	return Conversation{}, errors.New("not implemented")
}

// WaitingOnYou lists Contacts whose latest message came from the owner, oldest first.
func (t *Tracker) WaitingOnYou(ctx context.Context) ([]Waiting, error) {
	return nil, errors.New("not implemented")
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
	return tx.Commit()
}

// openersSince counts the Openers sent at or after since, and returns the time of the latest Opener ever sent.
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
