package tracker

import (
	"context"
	"database/sql"
	"errors"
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

// Open applies the tracker schema to db.
func Open(ctx context.Context, db *sql.DB, clock Clock) (*Tracker, error) {
	return nil, errors.New("not implemented")
}

// Enqueue puts an approved Contact in the Queue for its Opener.
func (t *Tracker) Enqueue(ctx context.Context, phone Phone, houseType HouseType) error {
	return errors.New("not implemented")
}

// RecordKnownChats remembers numbers that already chat with the account.
func (t *Tracker) RecordKnownChats(ctx context.Context, phones []Phone) error {
	return errors.New("not implemented")
}

func (t *Tracker) Conversation(ctx context.Context, phone Phone) (Conversation, error) {
	return Conversation{}, errors.New("not implemented")
}

// WaitingOnYou lists Contacts whose latest message came from the owner, oldest first.
func (t *Tracker) WaitingOnYou(ctx context.Context) ([]Waiting, error) {
	return nil, errors.New("not implemented")
}
