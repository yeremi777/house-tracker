package tracker

import (
	"context"
	"errors"
	"time"
)

var ErrLoggedOut = errors.New("whatsapp session logged out")

// WhatsApp is the operator's account as a linked device.
type WhatsApp interface {
	IsOnWhatsApp(ctx context.Context, phone Phone) (bool, error)
	Typing(ctx context.Context, phone Phone) error
	SendText(ctx context.Context, phone Phone, text string) (id string, at time.Time, err error)
}

// Notifier delivers alerts to the operator.
type Notifier interface {
	Notify(ctx context.Context, text string) error
}

// Policy limits when Openers go out and when reminders fire, in WIB hours.
type Policy struct {
	DailyCap     int
	GapMin       time.Duration
	GapMax       time.Duration
	TypingMin    time.Duration
	TypingMax    time.Duration
	SendFrom     int
	SendUntil    int
	RemindEvery  time.Duration
	RemindFrom   int
	RemindUntil  int
	PollInterval time.Duration
}

// Runner sends Openers and turns WhatsApp events into alerts while the service runs.
type Runner struct {
	tracker  *Tracker
	whatsapp WhatsApp
	notifier Notifier
	policy   Policy
}

func NewRunner(t *Tracker, wa WhatsApp, n Notifier, p Policy) (*Runner, error) {
	return nil, errors.New("not implemented")
}

// SendNext sends the next queued Opener when the Policy allows it, and returns when to call it again.
func (r *Runner) SendNext(ctx context.Context) (time.Time, error) {
	return time.Time{}, errors.New("not implemented")
}

// Receive records a message seen on the account and alerts on a Contact's reply.
func (r *Runner) Receive(ctx context.Context, m Message) error {
	return errors.New("not implemented")
}

// CatchUpDone sends one summary of the replies that arrived while the service was off.
func (r *Runner) CatchUpDone(ctx context.Context) error {
	return errors.New("not implemented")
}

// Remind repeats the alert for Contacts still Waiting on you.
func (r *Runner) Remind(ctx context.Context) error {
	return errors.New("not implemented")
}

// LoggedOut alerts the operator that the account unlinked this device.
func (r *Runner) LoggedOut(ctx context.Context) error {
	return errors.New("not implemented")
}
