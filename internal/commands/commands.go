package commands

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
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

	mu      sync.Mutex
	form    *addForm
	formSeq int
}

const shown = 5

var wib = time.FixedZone("WIB", 7*60*60)

var menu = []MenuItem{
	{"waiting", "Owners waiting for your reply"},
	{"chats", "Latest contacts and their state"},
	{"inbox", "Listings waiting for approval, with a Queue button per number and post links"},
	{"curation", "Source switches, Curate now, and the last curation; /curation <source> on|off changes one"},
	{"add", "Add a listing you found yourself, step by step"},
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

// Answer replies to one message: an answer to the open /add form, or a command; anything else gets the command list.
// A command ends an open form.
func (c *Commands) Answer(ctx context.Context, text string) telegram.Reply {
	c.mu.Lock()
	defer c.mu.Unlock()
	var (
		command string
		args    []string
	)
	if fields := strings.Fields(text); len(fields) > 0 {
		command, _, _ = strings.Cut(fields[0], "@")
		args = fields[1:]
	}
	if c.form != nil && !strings.HasPrefix(command, "/") {
		return c.fill(strings.TrimSpace(text))
	}
	if command == "/add" {
		c.formSeq++
		c.form = &addForm{id: c.formSeq, step: stepNumber}
		return c.form.prompt("")
	}
	reply := c.answer(ctx, command, args)
	if c.form != nil {
		c.form = nil
		reply.Text = "Add listing cancelled.\n\n" + reply.Text
	}
	return reply
}

func (c *Commands) answer(ctx context.Context, command string, args []string) telegram.Reply {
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
		panel, err := c.inboxPanel(ctx)
		if err != nil {
			return telegram.Reply{Text: "That failed: " + err.Error()}
		}
		return panel
	case "/curation":
		if len(args) == 0 {
			panel, err := c.curationPanel(ctx)
			if err != nil {
				return telegram.Reply{Text: "That failed: " + err.Error()}
			}
			return panel
		}
		reply = c.switchSource(ctx, args)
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

// inboxPanel shows the Inbox counts, up to five numbers in budget and five with an unknown price, each with a Queue button,
// and the posts without a WhatsApp number with their links.
func (c *Commands) inboxPanel(ctx context.Context) (telegram.Reply, error) {
	in, err := c.tracker.Inbox(ctx, c.budget)
	if err != nil {
		return telegram.Reply{}, err
	}
	var (
		b       strings.Builder
		buttons [][]telegram.Button
	)
	fmt.Fprintf(&b, "Inbox at Rp %s: %d in budget, %d price unknown, %d without WhatsApp",
		rupiah(c.budget), len(in.InBudget), len(in.UnknownPrice), len(in.LinkOnly))
	for _, section := range []struct {
		title   string
		entries []tracker.InboxEntry
	}{{"In budget", in.InBudget}, {"Price unknown", in.UnknownPrice}} {
		if len(section.entries) == 0 {
			continue
		}
		b.WriteString("\n\n" + section.title + ":")
		for _, e := range section.entries[:min(len(section.entries), shown)] {
			fmt.Fprintf(&b, "\n- %s", line(e.Listings[0], e.Phone.String()))
			buttons = append(buttons, []telegram.Button{{Text: "Queue " + e.Phone.String(), Data: "queue:" + e.Phone.String()}})
		}
	}
	if len(in.LinkOnly) > 0 {
		b.WriteString("\n\nWithout WhatsApp (follow up through the post):")
		for _, l := range in.LinkOnly[:min(len(in.LinkOnly), shown)] {
			fmt.Fprintf(&b, "\n- %s", line(l, ""))
		}
	}
	b.WriteString("\n\nQueue below, or open the dashboard for the rest:" + c.dashboardLinks())
	return telegram.Reply{Text: b.String(), Buttons: buttons}, nil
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

// switchSource changes one switch from a typed /curation <source> on|off.
func (c *Commands) switchSource(ctx context.Context, args []string) string {
	if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
		return curationUsage
	}
	if err := c.curator.Switch(ctx, args[0], args[1] == "on"); err != nil {
		if errors.Is(err, tracker.ErrUnknownSource) {
			return curationUsage
		}
		return err.Error()
	}
	return fmt.Sprintf("%s is %s. Send /curation and press Curate now to run a curation.", args[0], args[1])
}

// Press answers a tap on a button under a reply with that reply as it now is, below what the tap did.
func (c *Commands) Press(ctx context.Context, data string) telegram.Reply {
	c.mu.Lock()
	defer c.mu.Unlock()
	action, rest, _ := strings.Cut(data, ":")
	switch {
	case action == "add":
		return c.pressAdd(ctx, rest)
	case action == "queue", action == "yes", data == "inbox":
		return c.pressInbox(ctx, action, rest)
	}
	return c.pressCuration(ctx, data)
}

// pressInbox asks before queueing a number, queues it on Yes, and shows the Inbox again on Cancel.
func (c *Commands) pressInbox(ctx context.Context, action, raw string) telegram.Reply {
	panel, err := c.inboxPanel(ctx)
	if err != nil {
		return telegram.Reply{Text: "That failed: " + err.Error()}
	}
	if action == "inbox" {
		return panel
	}
	phone, err := tracker.ParsePhone(raw)
	if err != nil {
		panel.Text = "That button is out of date.\n\n" + panel.Text
		return panel
	}
	if action == "queue" {
		return telegram.Reply{
			Text: fmt.Sprintf("Queue %s? The Opener goes out within the send window.\n\n%s", phone, panel.Text),
			Buttons: [][]telegram.Button{{
				{Text: "Yes, queue " + phone.String(), Data: "yes:" + phone.String()},
				{Text: "Cancel", Data: "inbox"},
			}},
		}
	}
	var lead string
	in, err := c.tracker.Inbox(ctx, c.budget)
	switch {
	case err != nil:
		lead = "That failed: " + err.Error()
	case !inInbox(in, phone):
		lead = phone.String() + " is no longer in the Inbox, so nothing was queued."
	default:
		if err := c.tracker.Approve(ctx, phone); err != nil {
			lead = "Nothing was queued: " + err.Error()
		} else {
			lead = "Queued " + phone.String() + ". The Opener goes out within the send window."
		}
	}
	if panel, err = c.inboxPanel(ctx); err != nil {
		return telegram.Reply{Text: lead + "\n\nThat failed: " + err.Error()}
	}
	panel.Text = lead + "\n\n" + panel.Text
	return panel
}

func inInbox(in tracker.Inbox, phone tracker.Phone) bool {
	listed := func(e tracker.InboxEntry) bool { return e.Phone == phone }
	return slices.ContainsFunc(in.InBudget, listed) || slices.ContainsFunc(in.UnknownPrice, listed)
}

// pressCuration answers a tap under the curation panel with the panel as it now is, below what the tap did.
func (c *Commands) pressCuration(ctx context.Context, data string) telegram.Reply {
	var lead string
	action, source, _ := strings.Cut(data, ":")
	name, state, _ := strings.Cut(source, ":")
	switch {
	case data == "curate":
		lead = c.curate()
	case data == "refresh":
	case action == "switch" && (state == "on" || state == "off"):
		err := c.curator.Switch(ctx, name, state == "on")
		switch {
		case errors.Is(err, tracker.ErrUnknownSource):
			lead = "That button is out of date."
		case err != nil:
			lead = err.Error()
		}
	default:
		lead = "That button is out of date."
	}
	panel, err := c.curationPanel(ctx)
	if err != nil {
		panel = telegram.Reply{
			Text:    "Reading the switches failed: " + err.Error(),
			Buttons: [][]telegram.Button{{{Text: "Refresh", Data: "refresh"}}},
		}
	}
	if lead != "" {
		panel.Text = lead + "\n\n" + panel.Text
	}
	return panel
}

// curationPanel shows the Source switches and the last Curation, with a button per switchable Source and Curate now.
func (c *Commands) curationPanel(ctx context.Context) (telegram.Reply, error) {
	states, err := c.curator.Sources(ctx)
	if err != nil {
		return telegram.Reply{}, err
	}
	var switches []telegram.Button
	for _, s := range states {
		if s.Unavailable != "" {
			continue
		}
		target := "on"
		if s.On {
			target = "off"
		}
		label := strings.ToUpper(s.Name[:1]) + s.Name[1:] + ": turn " + target
		switches = append(switches, telegram.Button{Text: label, Data: "switch:" + s.Name + ":" + target})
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
		b.WriteString("\nNo curation since the tracker started. Press Curate now to run one.")
	case last.Running:
		fmt.Fprintf(&b, "\nLast curation: started %s, still running", last.Started.In(wib).Format("15:04"))
	default:
		b.WriteString("\n\n" + last.Summary)
	}
	rows := [][]telegram.Button{{{Text: "Curate now", Data: "curate"}}}
	if len(switches) > 0 {
		rows = append([][]telegram.Button{switches}, rows...)
	}
	return telegram.Reply{Text: b.String(), Buttons: rows}, nil
}

// curate starts a Curation and names its Sources, or says why it cannot.
func (c *Commands) curate() string {
	started, err := c.curator.Start()
	switch {
	case errors.Is(err, tracker.ErrNoSourceOn):
		return "Every source is off. Turn one on below, then press Curate now."
	case errors.Is(err, tracker.ErrCurationRunning):
		last, _ := c.curator.Last()
		return "A curation is already running since " + last.Started.In(wib).Format("15:04") + "."
	case err != nil:
		return "The curation did not start: " + err.Error()
	}
	return "Curation started for " + strings.Join(started, ", ") + ". A summary follows when it ends."
}
