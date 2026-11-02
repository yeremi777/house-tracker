package tracker

import (
	"context"
	"errors"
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

type Inbox struct {
	InBudget     []InboxEntry
	UnknownPrice []InboxEntry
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
	Phone         Phone
	Name          string
	HouseType     HouseType
	Status        Status
	LastMessageAt time.Time
	WaitingOnYou  bool
}

// AddListing records a Listing; its number shows in the Inbox until approved.
func (t *Tracker) AddListing(ctx context.Context, l Listing) error {
	return errors.New("not implemented")
}

// Approve moves a number from the Inbox to the Queue, asking about the house type of its first Listing.
func (t *Tracker) Approve(ctx context.Context, phone Phone) error {
	return errors.New("not implemented")
}

// Inbox lists the numbers waiting for approval against a Budget in rupiah.
func (t *Tracker) Inbox(ctx context.Context, budget int64) (Inbox, error) {
	return Inbox{}, errors.New("not implemented")
}

// Contacts lists every Contact, the ones Waiting on you first, then the latest activity first.
func (t *Tracker) Contacts(ctx context.Context) ([]ContactSummary, error) {
	return nil, errors.New("not implemented")
}

// Changes streams the number of each Contact or Listing that changes until stop is called.
func (t *Tracker) Changes() (changes <-chan Phone, stop func()) {
	return nil, func() {}
}
