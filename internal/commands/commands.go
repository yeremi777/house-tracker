package commands

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/yeremi777/house-tracker/internal/telegram"
	"github.com/yeremi777/house-tracker/internal/tracker"
)

// MenuItem is one command as a chat app's command menu lists it.
type MenuItem struct {
	Command     string
	Description string
}

// DashboardLink is one address of the dashboard and who can open it, such as "the local machine".
type DashboardLink struct {
	Where string
	URL   string
}

// Commands answers the operator's chat commands from the tracker.
type Commands struct {
	tracker   *tracker.Tracker
	curator   *tracker.Curator
	budget    int64
	dashboard []DashboardLink
}

const shown = 5

var wib = time.FixedZone("WIB", 7*60*60)

var menu = []MenuItem{
	{"waiting", "Owners waiting for your reply"},
	{"chats", "Latest contacts and their state"},
	{"inbox", "Listings waiting for approval, with post links"},
	{"curation", "Source switches and the last curation; /curation <source> on|off changes one"},
	{"curate", "Run a curation of the switched-on sources"},
	{"dashboard", "Dashboard links for the local machine and the VPN"},
	{"help", "List the commands"},
}

func New(tr *tracker.Tracker, budget int64, dashboard []DashboardLink, curator *tracker.Curator) (*Commands, error) {
	if budget <= 0 {
		return nil, errors.New("commands budget must be positive")
	}
	if len(dashboard) == 0 {
		return nil, errors.New("commands need at least one dashboard link")
	}
	if curator == nil {
		return nil, errors.New("commands need the curator")
	}
	return &Commands{tracker: tr, curator: curator, budget: budget, dashboard: dashboard}, nil
}

// dashboardLinks lists each dashboard address on its own line with who can open it.
func (c *Commands) dashboardLinks() string {
	var b strings.Builder
	for _, l := range c.dashboard {
		fmt.Fprintf(&b, "\n• On %s: %s", l.Where, l.URL)
	}
	return b.String()
}

func (c *Commands) Menu() []MenuItem { return menu }

// Answer replies to one message; anything that is not a known command gets the command list.
func (c *Commands) Answer(ctx context.Context, text string) telegram.Reply {
	var (
		command string
		args    []string
	)
	if fields := strings.Fields(text); len(fields) > 0 {
		command, _, _ = strings.Cut(fields[0], "@")
		args = fields[1:]
	}
	var (
		reply string
		err   error
	)
	switch command {
	case "/waiting":
		reply, err = c.waiting(ctx)
	case "/chats":
		reply, err = c.chats(ctx)
	case "/inbox":
		reply, err = c.inbox(ctx)
	case "/curation":
		reply, err = c.curation(ctx, args)
	case "/curate":
		reply = c.curate()
	case "/dashboard":
		reply = "Dashboard" + c.dashboardLinks()
	default:
		reply = help()
	}
	if err != nil {
		return telegram.Reply{Text: "That failed: " + err.Error()}
	}
	return telegram.Reply{Text: reply}
}

// Press answers a tap on one of the buttons under a /curation reply with the rewritten message.
func (c *Commands) Press(ctx context.Context, data string) telegram.Reply {
	return telegram.Reply{Text: "not implemented"}
}

func help() string {
	var b strings.Builder
	b.WriteString("Commands:")
	for _, m := range menu {
		fmt.Fprintf(&b, "\n/%s - %s", m.Command, m.Description)
	}
	return b.String()
}

func (c *Commands) waiting(ctx context.Context) (string, error) {
	waiting, err := c.tracker.WaitingOnYou(ctx)
	if err != nil || len(waiting) == 0 {
		return "No one is waiting on you.", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s waiting on you:", contacts(len(waiting)))
	for _, w := range waiting {
		fmt.Fprintf(&b, "\n- %s since %s %s", name(w.Name, w.Phone), w.Since.In(wib).Format("2 Jan 15:04"), waLink(w.Phone))
	}
	return b.String(), nil
}

func (c *Commands) chats(ctx context.Context) (string, error) {
	list, err := c.tracker.Contacts(ctx)
	if err != nil || len(list) == 0 {
		return "No contacts yet. Approve numbers in the Inbox.", err
	}
	var b strings.Builder
	b.WriteString("Latest contacts:")
	for _, ct := range list[:min(len(list), 10)] {
		state := string(ct.Status)
		if ct.WaitingOnYou {
			state = "waiting on you"
		}
		if ct.ReachedBy == tracker.ReachedByYou {
			state += " · by you"
		}
		fmt.Fprintf(&b, "\n- %s · %s · %s %s", name(ct.Name, ct.Phone), ct.HouseType, state, waLink(ct.Phone))
	}
	return b.String(), nil
}

func (c *Commands) inbox(ctx context.Context) (string, error) {
	in, err := c.tracker.Inbox(ctx, c.budget)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Inbox at Rp %s: %d in budget, %d price unknown, %d without WhatsApp",
		rupiah(c.budget), len(in.InBudget), len(in.UnknownPrice), len(in.LinkOnly))
	if len(in.InBudget) > 0 {
		b.WriteString("\n\nIn budget:")
		for _, e := range in.InBudget[:min(len(in.InBudget), shown)] {
			fmt.Fprintf(&b, "\n- %s", line(e.Listings[0], e.Phone.String()))
		}
	}
	if len(in.LinkOnly) > 0 {
		b.WriteString("\n\nWithout WhatsApp (follow up through the post):")
		for _, l := range in.LinkOnly[:min(len(in.LinkOnly), shown)] {
			fmt.Fprintf(&b, "\n- %s", line(l, ""))
		}
	}
	b.WriteString("\n\nApprove on the dashboard:" + c.dashboardLinks())
	return b.String(), nil
}

// line formats a Listing as price, type, area, number, and post link.
func line(l tracker.Listing, phone string) string {
	parts := []string{"price unknown"}
	if l.Price > 0 {
		parts[0] = "Rp " + rupiah(l.Price)
	}
	parts = append(parts, l.HouseType.String())
	for _, part := range []string{l.Area, phone} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	text := strings.Join(parts, " · ")
	if l.URL != "" {
		text += " " + l.URL
	}
	return text
}

func contacts(n int) string {
	if n == 1 {
		return "1 contact"
	}
	return strconv.Itoa(n) + " contacts"
}

func name(n string, p tracker.Phone) string {
	if n != "" {
		return n
	}
	return p.String()
}

func waLink(p tracker.Phone) string {
	return "https://wa.me/" + strings.TrimPrefix(p.String(), "+")
}

func rupiah(n int64) string {
	digits := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, ch := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(ch)
	}
	return b.String()
}

const curationUsage = "Use /curation <source> on|off, such as /curation facebook on."

// curation shows the Source switches and the last Curation, or changes one switch.
func (c *Commands) curation(ctx context.Context, args []string) (string, error) {
	if len(args) > 0 {
		if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
			return curationUsage, nil
		}
		if err := c.curator.Switch(ctx, args[0], args[1] == "on"); err != nil {
			if errors.Is(err, tracker.ErrUnknownSource) {
				return curationUsage, nil
			}
			return err.Error(), nil
		}
		return fmt.Sprintf("%s is %s. Send /curate to run a curation.", args[0], args[1]), nil
	}
	states, err := c.curator.Sources(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("Curation sources")
	for _, s := range states {
		switch {
		case s.Unavailable != "":
			fmt.Fprintf(&b, "\n• %s: unavailable (%s)", s.Name, s.Unavailable)
		case s.On:
			fmt.Fprintf(&b, "\n• %s: on", s.Name)
		default:
			fmt.Fprintf(&b, "\n• %s: off", s.Name)
		}
	}
	last, ok := c.curator.Last()
	switch {
	case !ok:
		b.WriteString("\nNo curation since the tracker started. Send /curate to run one.")
	case last.Running:
		fmt.Fprintf(&b, "\nLast curation: started %s, still running", last.Started.In(wib).Format("15:04"))
	default:
		b.WriteString("\n\n" + last.Summary)
	}
	return b.String(), nil
}

// curate starts a Curation and names its Sources, or says why it cannot.
func (c *Commands) curate() string {
	started, err := c.curator.Start()
	switch {
	case errors.Is(err, tracker.ErrNoSourceOn):
		return "Every source is off. Turn one on with /curation facebook on, then send /curate."
	case errors.Is(err, tracker.ErrCurationRunning):
		last, _ := c.curator.Last()
		return "A curation is already running since " + last.Started.In(wib).Format("15:04") + "."
	case err != nil:
		return "The curation did not start: " + err.Error()
	}
	return "Curation started for " + strings.Join(started, ", ") + ". A summary follows when it ends."
}
