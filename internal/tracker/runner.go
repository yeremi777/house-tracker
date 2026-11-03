package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"
)

var ErrLoggedOut = errors.New("whatsapp session logged out")

var wib = time.FixedZone("WIB", 7*60*60)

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

// Policy limits when Openers go out, in WIB hours.
type Policy struct {
	DailyCap     int
	GapMin       time.Duration
	GapMax       time.Duration
	TypingMin    time.Duration
	TypingMax    time.Duration
	SendFrom     int
	SendUntil    int
	PollInterval time.Duration
}

func (p Policy) validate() error {
	switch {
	case p.DailyCap < 1:
		return errors.New("daily cap must be at least 1")
	case p.GapMin <= 0 || p.GapMin > p.GapMax:
		return errors.New("gap must satisfy 0 < min <= max")
	case p.TypingMin < 0 || p.TypingMin > p.TypingMax:
		return errors.New("typing must satisfy 0 <= min <= max")
	case p.SendFrom < 0 || p.SendFrom >= p.SendUntil || p.SendUntil > 24:
		return errors.New("send window must satisfy 0 <= from < until <= 24")
	case p.PollInterval <= 0:
		return errors.New("poll interval must be positive")
	}
	return nil
}

// Runner sends Openers and turns WhatsApp events into alerts while the service runs.
type Runner struct {
	tracker  *Tracker
	whatsapp WhatsApp
	notifier Notifier
	policy   Policy
	gap      time.Duration
	started  time.Time

	mu     sync.Mutex
	missed []Phone
}

func NewRunner(t *Tracker, wa WhatsApp, n Notifier, p Policy) (*Runner, error) {
	if err := p.validate(); err != nil {
		return nil, fmt.Errorf("invalid policy: %w", err)
	}
	return &Runner{tracker: t, whatsapp: wa, notifier: n, policy: p, gap: between(p.GapMin, p.GapMax), started: t.clock.Now()}, nil
}

// SendNext sends the next queued Opener when the Policy allows it, and returns when to call it again.
func (r *Runner) SendNext(ctx context.Context) (time.Time, error) {
	t := r.tracker
	now := t.clock.Now()
	earliest, err := r.earliestSend(ctx, now)
	if err != nil {
		return time.Time{}, err
	}
	if earliest.After(now) {
		return earliest, nil
	}
	var (
		phone     Phone
		houseType HouseType
	)
	err = t.db.QueryRowContext(ctx,
		`SELECT phone, house_type FROM contact WHERE status = 'queued' ORDER BY queued_at, phone LIMIT 1`,
	).Scan(&phone.e164, &houseType.name)
	if errors.Is(err, sql.ErrNoRows) {
		return now.Add(r.policy.PollInterval), nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("read queue: %w", err)
	}
	if err := t.setStatus(ctx, phone, "queued", "sending"); err != nil {
		return time.Time{}, err
	}
	// The Contact is requeued even after ctx is cancelled, so a stop never strands it.
	requeue := func() error { return t.setStatus(context.WithoutCancel(ctx), phone, "sending", "queued") }
	skip, err := r.skipReason(ctx, phone)
	if err != nil {
		return time.Time{}, errors.Join(err, requeue())
	}
	switch skip {
	case "chatted":
		return now, t.markReachedByYou(ctx, phone)
	case "not_on_wa":
		return now, t.setStatus(ctx, phone, "sending", skip)
	}
	sent, err := r.typeAndSend(ctx, phone, houseType)
	if err != nil {
		return time.Time{}, errors.Join(err, requeue())
	}
	if err := t.recordOpener(ctx, sent); err != nil {
		return time.Time{}, err
	}
	r.gap = between(r.policy.GapMin, r.policy.GapMax)
	return r.earliestSend(ctx, sent.At)
}

// earliestSend is the first moment the send window, daily cap, and gap allow an Opener.
func (r *Runner) earliestSend(ctx context.Context, now time.Time) (time.Time, error) {
	local := now.In(wib)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, wib)
	windowStart := dayStart.Add(time.Duration(r.policy.SendFrom) * time.Hour)
	windowEnd := dayStart.Add(time.Duration(r.policy.SendUntil) * time.Hour)
	tomorrow := windowStart.AddDate(0, 0, 1)
	switch {
	case now.Before(windowStart):
		return windowStart, nil
	case !now.Before(windowEnd):
		return tomorrow, nil
	}
	sentToday, lastSent, err := r.tracker.openersSince(ctx, dayStart)
	if err != nil {
		return time.Time{}, err
	}
	if sentToday >= r.policy.DailyCap {
		return tomorrow, nil
	}
	if gapEnd := lastSent.Add(r.gap); gapEnd.After(now) {
		return gapEnd, nil
	}
	return now, nil
}

func (r *Runner) skipReason(ctx context.Context, phone Phone) (string, error) {
	chatted, err := r.tracker.hasChat(ctx, phone)
	if err != nil {
		return "", err
	}
	if chatted {
		return "chatted", nil
	}
	onWA, err := r.whatsapp.IsOnWhatsApp(ctx, phone)
	if err != nil {
		return "", fmt.Errorf("check %s on whatsapp: %w", phone, err)
	}
	if !onWA {
		return "not_on_wa", nil
	}
	return "", nil
}

func (r *Runner) typeAndSend(ctx context.Context, phone Phone, houseType HouseType) (Message, error) {
	if err := r.whatsapp.Typing(ctx, phone); err != nil {
		return Message{}, fmt.Errorf("show typing to %s: %w", phone, err)
	}
	if err := r.tracker.clock.Sleep(ctx, between(r.policy.TypingMin, r.policy.TypingMax)); err != nil {
		return Message{}, err
	}
	text := openerText(r.tracker.clock.Now(), houseType)
	id, sentAt, err := r.whatsapp.SendText(ctx, phone, text)
	if err != nil {
		return Message{}, fmt.Errorf("send opener to %s: %w", phone, err)
	}
	return Message{ID: id, Phone: phone, Direction: Outgoing, Text: text, At: sentAt}, nil
}

func openerText(at time.Time, houseType HouseType) string {
	var greeting string
	switch hour := at.In(wib).Hour(); {
	case hour < 11:
		greeting = "pagi"
	case hour < 15:
		greeting = "siang"
	case hour < 18:
		greeting = "sore"
	default:
		greeting = "malam"
	}
	return fmt.Sprintf("halo selamat %s, saya mau bertanya soal %s?", greeting, houseType.name)
}

func between(lo, hi time.Duration) time.Duration {
	return lo + rand.N(hi-lo+1)
}

// Receive records a message seen on the account and alerts on a Contact's reply.
func (r *Runner) Receive(ctx context.Context, m Message) error {
	if m.Phone == (Phone{}) || m.ID == "" || (m.Direction != Incoming && m.Direction != Outgoing) {
		return fmt.Errorf("receive: incomplete message %+v", m)
	}
	name, isNew, err := r.tracker.recordMessage(ctx, m)
	if err != nil || !isNew || m.Direction != Incoming {
		return err
	}
	if m.At.Before(r.started) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !slices.Contains(r.missed, m.Phone) {
			r.missed = append(r.missed, m.Phone)
		}
		return nil
	}
	if err := r.notifier.Notify(ctx, replyAlert(name, m)); err != nil {
		return fmt.Errorf("alert reply from %s: %w", m.Phone, err)
	}
	return nil
}

func displayName(name string, phone Phone) string {
	if name != "" {
		return name
	}
	return phone.e164
}

func waLink(phone Phone) string {
	return "https://wa.me/" + strings.TrimPrefix(phone.e164, "+")
}

func replyAlert(name string, m Message) string {
	text := m.Text
	if text == "" && m.Location != nil {
		text = "(shared a location)"
	}
	return fmt.Sprintf("%s replied:\n%s\n%s", displayName(name, m.Phone), text, waLink(m.Phone))
}

// CatchUpDone sends one line asking the operator to check /waiting when Contacts who replied while the service was off
// are still Waiting on you.
func (r *Runner) CatchUpDone(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.missed) == 0 {
		return nil
	}
	waiting, err := r.tracker.WaitingOnYou(ctx)
	if err != nil {
		return err
	}
	still := 0
	for _, w := range waiting {
		if slices.Contains(r.missed, w.Phone) {
			still++
		}
	}
	if still > 0 {
		if err := r.notifier.Notify(ctx, contacts(still)+" replied while the tracker was off. Send /waiting to see them."); err != nil {
			return fmt.Errorf("alert missed replies: %w", err)
		}
	}
	r.missed = nil
	return nil
}

// LoggedOut alerts the operator that the account unlinked this device.
func (r *Runner) LoggedOut(ctx context.Context) error {
	err := r.notifier.Notify(ctx, "WhatsApp logged this device out. Run `tracker pair` to link it again, then `tracker run`.")
	return errors.Join(ErrLoggedOut, err)
}

func contacts(n int) string {
	if n == 1 {
		return "1 contact"
	}
	return fmt.Sprintf("%d contacts", n)
}
