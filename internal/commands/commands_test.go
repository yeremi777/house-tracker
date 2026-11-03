package commands_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/yeremi777/house-tracker/internal/commands"
	"github.com/yeremi777/house-tracker/internal/telegram"
	"github.com/yeremi777/house-tracker/internal/tracker"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }
func (c *clock) Sleep(ctx context.Context, d time.Duration) error {
	c.now = c.now.Add(d)
	return ctx.Err()
}

type quiet struct{}

func (quiet) Notify(context.Context, string) error { return nil }

type item struct{ items []tracker.SourceItem }

func (s item) Name() string { return "fb" }
func (s item) Page(context.Context, string, time.Time) ([]tracker.SourceItem, string, error) {
	return s.items, "", nil
}

type offers map[string]tracker.Classification

func (o offers) Classify(_ context.Context, posts []tracker.PostToClassify) ([]tracker.Classification, error) {
	out := make([]tracker.Classification, len(posts))
	for i, p := range posts {
		out[i] = o[strings.Fields(p.Text)[0]]
	}
	return out, nil
}

var wib = time.FixedZone("WIB", 7*60*60)

func setup(t *testing.T) (*tracker.Tracker, *tracker.Runner, *commands.Commands) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	tr, err := tracker.Open(context.Background(), db, &clock{now: time.Date(2026, 11, 3, 9, 0, 0, 0, wib)})
	if err != nil {
		t.Fatal(err)
	}
	r, err := tracker.NewRunner(tr, nil, quiet{}, tracker.Policy{DailyCap: 20, GapMin: time.Minute, GapMax: time.Minute,
		SendFrom: 8, SendUntil: 20, RemindEvery: 30 * time.Minute, RemindFrom: 8, RemindUntil: 21, PollInterval: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	c, err := commands.New(tr, 1_300_000, []commands.DashboardLink{
		{Where: "the local machine", URL: "http://127.0.0.1:8080"},
		{Where: "other devices over the VPN", URL: "http://10.10.0.39:8080"},
	}, curator(t, tr, quiet{}))
	if err != nil {
		t.Fatal(err)
	}
	return tr, r, c
}

func answer(t *testing.T, c *commands.Commands, text string) string {
	t.Helper()
	return c.Answer(context.Background(), text).Text
}

func TestWaitingListsWhoWaitsOnYouWithAWhatsAppLink(t *testing.T) {
	tr, r, c := setup(t)
	if got := answer(t, c, "/waiting"); got != "No one is waiting on you." {
		t.Errorf("empty /waiting = %q", got)
	}
	ctx := context.Background()
	p, _ := tracker.ParsePhone("081234567890")
	if err := tr.AddListing(ctx, tracker.Listing{Phone: p, Source: "manual", HouseType: tracker.Kost}); err != nil {
		t.Fatal(err)
	}
	if err := tr.Approve(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := r.Receive(ctx, tracker.Message{ID: "in-1", Phone: p, Direction: tracker.Incoming, Text: "iya", PushName: "Bu Sari", At: time.Date(2026, 11, 3, 9, 10, 0, 0, wib)}); err != nil {
		t.Fatal(err)
	}

	want := "1 contact waiting on you:\n- Bu Sari since 3 Nov 09:10 https://wa.me/6281234567890"
	if got := answer(t, c, "/waiting@HouseTrackerBot"); got != want {
		t.Errorf("/waiting = %q, want %q", got, want)
	}
	if got := answer(t, c, "/chats"); !strings.Contains(got, "Bu Sari") || !strings.Contains(got, "waiting on you") || !strings.Contains(got, "https://wa.me/6281234567890") {
		t.Errorf("/chats = %q, want the contact, its state, and its link", got)
	}
	byHand, _ := tracker.ParsePhone("082222222222")
	if err := tr.AddListing(ctx, tracker.Listing{Phone: byHand, Source: "manual", HouseType: tracker.Kost}); err != nil {
		t.Fatal(err)
	}
	if err := r.Receive(ctx, tracker.Message{ID: "phone-1", Phone: byHand, Direction: tracker.Outgoing, Text: "halo", At: time.Date(2026, 11, 3, 9, 20, 0, 0, wib)}); err != nil {
		t.Fatal(err)
	}
	if got := answer(t, c, "/chats"); !strings.Contains(got, "+6282222222222 · kost · sent · by you") {
		t.Errorf("/chats = %q, want the contact chatted by hand marked by you", got)
	}
}

func TestInboxCountsEachSectionAndLinksThePosts(t *testing.T) {
	tr, _, c := setup(t)
	src := item{items: []tracker.SourceItem{
		{ID: "a", Post: &tracker.Post{Text: "cheap kost WA 0812 1111 2222", URL: "https://facebook.com/a"}},
		{ID: "b", Post: &tracker.Post{Text: "unpriced kost WA 0813 3333 4444", URL: "https://facebook.com/b"}},
		{ID: "c", Post: &tracker.Post{Text: "dmonly kosan kuningan dm ya", URL: "https://threads.com/t/c"}},
	}}
	cls := offers{
		"cheap":    {Kind: tracker.KindOffer, Price: 1_200_000, Area: "Tebet"},
		"unpriced": {Kind: tracker.KindOffer},
		"dmonly":   {Kind: tracker.KindOffer, Price: 1_100_000, Area: "Kuningan"},
	}
	if _, err := tr.Curate(context.Background(), src, 10, 72*time.Hour, cls); err != nil {
		t.Fatal(err)
	}

	got := answer(t, c, "/inbox")

	for _, want := range []string{
		"Inbox at Rp 1.300.000: 1 in budget, 1 price unknown, 1 without WhatsApp",
		"Rp 1.200.000 · kost · Tebet · +6281211112222 https://facebook.com/a",
		"Rp 1.100.000 · kost · Kuningan https://threads.com/t/c",
		"Queue below, or open the dashboard for the rest:\n• On the local machine: http://127.0.0.1:8080\n• On other devices over the VPN: http://10.10.0.39:8080",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("/inbox misses %q:\n%s", want, got)
		}
	}
}

func TestInboxLeavesOutWhatWasChecked(t *testing.T) {
	tr, _, c := setup(t)
	ctx := context.Background()
	src := item{items: []tracker.SourceItem{
		{ID: "a", Post: &tracker.Post{Text: "cheap kost WA 0812 1111 2222", URL: "https://facebook.com/a"}},
		{ID: "c", Post: &tracker.Post{Text: "dmonly kosan kuningan dm ya", URL: "https://threads.com/t/c"}},
	}}
	cls := offers{"cheap": {Kind: tracker.KindOffer, Price: 1_200_000}, "dmonly": {Kind: tracker.KindOffer, Price: 1_100_000}}
	if _, err := tr.Curate(ctx, src, 10, 72*time.Hour, cls); err != nil {
		t.Fatal(err)
	}
	in, err := tr.Inbox(ctx, 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	if err := tr.Skip(ctx, in.InBudget[0].Phone); err != nil {
		t.Fatal(err)
	}
	if err := tr.MarkDone(ctx, in.LinkOnly[0].ID); err != nil {
		t.Fatal(err)
	}

	if got := answer(t, c, "/inbox"); !strings.Contains(got, "Inbox at Rp 1.300.000: 0 in budget, 0 price unknown, 0 without WhatsApp") {
		t.Errorf("/inbox = %q, want every section empty after skip and done", got)
	}
}

func TestDashboardAndHelp(t *testing.T) {
	_, _, c := setup(t)
	want := "Dashboard\n• On the local machine: http://127.0.0.1:8080\n• On other devices over the VPN: http://10.10.0.39:8080"
	if got := answer(t, c, "/dashboard"); got != want {
		t.Errorf("/dashboard = %q, want %q", got, want)
	}
	for _, text := range []string{"/help", "/start", "/unknown", "halo", "", "   "} {
		if got := answer(t, c, text); !strings.Contains(got, "/waiting") || !strings.Contains(got, "/inbox") {
			t.Errorf("%q = %q, want the command list", text, got)
		}
	}
}

func TestMenuListsEveryCommand(t *testing.T) {
	_, _, c := setup(t)
	var names []string
	for _, m := range c.Menu() {
		names = append(names, m.Command)
	}
	if strings.Join(names, ",") != "waiting,chats,inbox,curation,add,dashboard,help" {
		t.Errorf("menu = %v", names)
	}
}

type facebook struct{ item }

func (facebook) Name() string { return "facebook" }

// curator offers facebook from one listing post, and maps without its key.
func curator(t *testing.T, tr *tracker.Tracker, n tracker.Notifier) *tracker.Curator {
	t.Helper()
	fb := facebook{item{items: []tracker.SourceItem{{ID: "a", Listing: &tracker.Listing{Phone: mustPhone(t, "081211112222"), HouseType: tracker.Kost}}}}}
	cur, err := tracker.NewCurator(context.Background(), tr, []tracker.CuratorSource{
		{Name: "facebook", Source: fb},
		{Name: "maps", Unavailable: "GOOGLE_PLACES_API_KEY is not set"},
	}, map[string]int{"facebook": 10}, 72*time.Hour, nil, n)
	if err != nil {
		t.Fatal(err)
	}
	return cur
}

func mustPhone(t *testing.T, raw string) tracker.Phone {
	t.Helper()
	p, err := tracker.ParsePhone(raw)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type told chan string

func (c told) Notify(_ context.Context, text string) error {
	c <- text
	return nil
}

func TestCurationShowsAndChangesTheSourceSwitches(t *testing.T) {
	_, _, c := setup(t)
	want := "Curation sources\n• facebook: off\n• maps: unavailable (GOOGLE_PLACES_API_KEY is not set)\nNo curation since the tracker started. Press Curate now to run one."
	if got := answer(t, c, "/curation"); got != want {
		t.Errorf("/curation = %q, want %q", got, want)
	}
	if got := answer(t, c, "/curation facebook on"); got != "facebook is on. Send /curation and press Curate now to run a curation." {
		t.Errorf("/curation facebook on = %q", got)
	}
	if got := answer(t, c, "/curation"); !strings.Contains(got, "• facebook: on") {
		t.Errorf("/curation after switching on = %q", got)
	}
	usage := "Use /curation <source> on|off, such as /curation facebook on."
	for bad, want := range map[string]string{
		"/curation maps on":        "maps cannot switch on: GOOGLE_PLACES_API_KEY is not set",
		"/curation mamikos on":     usage,
		"/curation facebook maybe": usage,
	} {
		if got := answer(t, c, bad); got != want {
			t.Errorf("%s = %q, want %q", bad, got, want)
		}
	}
}

func TestCurateNowIsAButtonAndItsSummaryShowsInCuration(t *testing.T) {
	tr, _, _ := setup(t)
	tell := make(told, 2)
	c, err := commands.New(tr, 1_300_000, []commands.DashboardLink{{Where: "the local machine", URL: "http://127.0.0.1:8080"}}, curator(t, tr, tell))
	if err != nil {
		t.Fatal(err)
	}

	if got := answer(t, c, "/curate"); !strings.HasPrefix(got, "Commands:") || strings.Contains(got, "/curate ") {
		t.Errorf("/curate = %q, want the command list without /curate", got)
	}
	answer(t, c, "/curation facebook on")
	if got := c.Press(context.Background(), "curate").Text; !strings.HasPrefix(got, "Curation started for facebook. A summary follows when it ends.") {
		t.Errorf("Curate now = %q", got)
	}
	select {
	case done := <-tell:
		if !strings.Contains(done, "• facebook: 1 fetched, 1 new, 1 listings") {
			t.Errorf("summary = %q", done)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no summary within 5s")
	}
	if got := answer(t, c, "/curation"); !strings.Contains(got, "Curation done (started 09:00)\n• facebook: 1 fetched, 1 new, 1 listings") {
		t.Errorf("/curation after a run = %q, want the last curation", got)
	}
}

func TestCurationButtonsSwitchSourcesAndCurateInPlace(t *testing.T) {
	tr, _, _ := setup(t)
	tell := make(told, 2)
	c, err := commands.New(tr, 1_300_000, []commands.DashboardLink{{Where: "the local machine", URL: "http://127.0.0.1:8080"}}, curator(t, tr, tell))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	buttons := func(r telegram.Reply) string {
		var rows []string
		for _, row := range r.Buttons {
			var keys []string
			for _, b := range row {
				keys = append(keys, b.Text+"="+b.Data)
			}
			rows = append(rows, strings.Join(keys, " "))
		}
		return strings.Join(rows, " | ")
	}

	shown := c.Answer(ctx, "/curation")
	if got := buttons(shown); got != "Facebook: turn on=switch:facebook:on | Curate now=curate" {
		t.Errorf("/curation buttons = %q, want facebook on and Curate now, nothing for maps", got)
	}
	if got := c.Press(ctx, "curate"); !strings.HasPrefix(got.Text, "Every source is off. Turn one on below, then press Curate now.") || !strings.Contains(got.Text, "Curation sources") || buttons(got) != buttons(shown) {
		t.Errorf("Curate now with every source off = %q with %q", got.Text, buttons(got))
	}

	on := c.Press(ctx, "switch:facebook:on")
	if !strings.HasPrefix(on.Text, "Curation sources\n• facebook: on") || buttons(on) != "Facebook: turn off=switch:facebook:off | Curate now=curate" {
		t.Errorf("after turning facebook on = %q with %q", on.Text, buttons(on))
	}
	if again := c.Press(ctx, "switch:facebook:on"); again.Text != on.Text || buttons(again) != buttons(on) {
		t.Errorf("an old turn-on button = %q, want the same message as before", again.Text)
	}
	if refreshed := c.Press(ctx, "refresh"); refreshed.Text != on.Text || buttons(refreshed) != buttons(on) {
		t.Errorf("refresh = %q, want the panel as it is", refreshed.Text)
	}
	if gone := c.Press(ctx, "switch:instagram:on"); !strings.HasPrefix(gone.Text, "That button is out of date.\n\nCuration sources") {
		t.Errorf("a button for a removed source = %q", gone.Text)
	}
	if refused := c.Press(ctx, "switch:maps:on"); !strings.HasPrefix(refused.Text, "maps cannot switch on: GOOGLE_PLACES_API_KEY is not set\n\nCuration sources") {
		t.Errorf("a maps button = %q, want the refusal above the switches", refused.Text)
	}

	started := c.Press(ctx, "curate")
	if !strings.HasPrefix(started.Text, "Curation started for facebook. A summary follows when it ends.\n\nCuration sources") || buttons(started) == "" {
		t.Errorf("Curate now = %q with %q", started.Text, buttons(started))
	}
	select {
	case <-tell:
	case <-time.After(5 * time.Second):
		t.Fatal("no summary within 5s")
	}
	if typed := answer(t, c, "/curation facebook off"); typed != "facebook is off. Send /curation and press Curate now to run a curation." {
		t.Errorf("typed /curation facebook off = %q", typed)
	}
}

// buttonsOf lists a reply's buttons as text=data, rows joined by " | ".
func buttonsOf(r telegram.Reply) string {
	var rows []string
	for _, row := range r.Buttons {
		var keys []string
		for _, b := range row {
			keys = append(keys, b.Text+"="+b.Data)
		}
		rows = append(rows, strings.Join(keys, " "))
	}
	return strings.Join(rows, " | ")
}

func queued(t *testing.T, tr *tracker.Tracker) []string {
	t.Helper()
	contacts, err := tr.Contacts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var phones []string
	for _, c := range contacts {
		phones = append(phones, c.Phone.String())
	}
	return phones
}

func TestInboxQueuesANumberAfterAskingFirst(t *testing.T) {
	tr, _, c := setup(t)
	ctx := context.Background()
	for raw, price := range map[string]int64{"081111111111": 1_000_000, "082222222222": 0, "083333333333": 2_000_000, "084444444444": 0} {
		if err := tr.AddListing(ctx, tracker.Listing{Phone: mustPhone(t, raw), Source: "manual", HouseType: tracker.Kost, Price: price}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tr.Skip(ctx, mustPhone(t, "084444444444")); err != nil {
		t.Fatal(err)
	}

	shown := c.Answer(ctx, "/inbox")
	if got := buttonsOf(shown); got != "Queue +6281111111111=queue:+6281111111111 | Queue +6282222222222=queue:+6282222222222" {
		t.Errorf("/inbox buttons = %q, want one per in-budget and price-unknown number", got)
	}
	if !strings.Contains(shown.Text, "Price unknown:\n- price unknown · kost · +6282222222222") {
		t.Errorf("/inbox misses the price-unknown number:\n%s", shown.Text)
	}

	ask := c.Press(ctx, "queue:+6281111111111")
	if !strings.HasPrefix(ask.Text, "Queue +6281111111111? The Opener goes out within the send window.") ||
		buttonsOf(ask) != "Yes, queue +6281111111111=yes:+6281111111111 Cancel=inbox" {
		t.Errorf("a Queue tap = %q with %q, want a question with Yes and Cancel", ask.Text, buttonsOf(ask))
	}
	if cancelled := c.Press(ctx, "inbox"); cancelled.Text != shown.Text || buttonsOf(cancelled) != buttonsOf(shown) || len(queued(t, tr)) != 0 {
		t.Errorf("Cancel = %q, want the list unchanged and nothing queued", cancelled.Text)
	}

	yes := c.Press(ctx, "yes:+6281111111111")
	if !strings.HasPrefix(yes.Text, "Queued +6281111111111. The Opener goes out within the send window.") || strings.Contains(buttonsOf(yes), "queue:+6281111111111") {
		t.Errorf("Yes = %q with %q, want it queued and gone from the buttons", yes.Text, buttonsOf(yes))
	}
	if got := queued(t, tr); len(got) != 1 || got[0] != "+6281111111111" {
		t.Errorf("queue = %v, want +6281111111111", got)
	}

	for _, stale := range []string{"+6281111111111", "+6283333333333", "+6284444444444"} {
		if refused := c.Press(ctx, "yes:"+stale); !strings.HasPrefix(refused.Text, stale+" is no longer in the Inbox, so nothing was queued.") {
			t.Errorf("Yes for %s = %q, want a refusal", stale, refused.Text)
		}
	}
	if got := queued(t, tr); len(got) != 1 {
		t.Errorf("queue after stale taps = %v, want only the first number", got)
	}
}

// tap presses the button labelled text under r, or fails when r has none.
func tap(t *testing.T, c *commands.Commands, r telegram.Reply, text string) telegram.Reply {
	t.Helper()
	for _, row := range r.Buttons {
		for _, b := range row {
			if b.Text == text {
				return c.Press(context.Background(), b.Data)
			}
		}
	}
	t.Fatalf("no %q button under %q", text, r.Text)
	return telegram.Reply{}
}

func labels(r telegram.Reply) string {
	var names []string
	for _, row := range r.Buttons {
		for _, b := range row {
			names = append(names, b.Text)
		}
	}
	return strings.Join(names, ", ")
}

func TestAddWalksFourStepsToTheInbox(t *testing.T) {
	tr, _, c := setup(t)
	ctx := context.Background()
	step := func(r telegram.Reply, prefix, buttons string) telegram.Reply {
		t.Helper()
		if !strings.HasPrefix(r.Text, prefix) || labels(r) != buttons {
			t.Errorf("reply = %q with %q, want %q with %q", r.Text, labels(r), prefix, buttons)
		}
		return r
	}

	step(c.Answer(ctx, "/add"), "Add listing, step 1 of 4: send the WhatsApp number, such as 081234567890.", "Cancel")
	houseType := step(c.Answer(ctx, "0812 3456 7890"), "Step 2 of 4: house type?", "Kost, Kontrakan, Cancel")
	price := step(tap(t, c, houseType, "Kost"), "Step 3 of 4: send the monthly price, such as 1,2jt.", "No price, Cancel")
	step(tap(t, c, houseType, "Kontrakan"), "That button is out of date. Step 3 of 4:", "No price, Cancel")
	step(c.Answer(ctx, "   "), "Send the answer as text. Step 3 of 4:", "No price, Cancel")
	step(c.Answer(ctx, "murah"), "That isn't a rupiah amount. Step 3 of 4:", "No price, Cancel")
	step(c.Answer(ctx, "1,2jt"), "Step 4 of 4: send a note about the place.", "No note, Cancel")
	step(tap(t, c, price, "No price"), "That button is out of date. Step 4 of 4:", "No note, Cancel")
	confirm := step(c.Answer(ctx, "dekat stasiun Tebet"), "Add this to the Inbox?\nRp 1.200.000 · kost · +6281234567890 · dekat stasiun Tebet", "Add to Inbox, Cancel")
	added := step(tap(t, c, confirm, "Add to Inbox"), "Added +6281234567890 to the Inbox.", "Queue +6281234567890")
	if buttonsOf(added) != "Queue +6281234567890=queue:+6281234567890" {
		t.Errorf("queue button = %q", buttonsOf(added))
	}

	in, err := tr.Inbox(ctx, 1_300_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.InBudget) != 1 || in.InBudget[0].Listings[0].Price != 1_200_000 || in.InBudget[0].Listings[0].Note != "dekat stasiun Tebet" || in.InBudget[0].Listings[0].Source != "manual" {
		t.Errorf("inbox = %+v, want the manual 1.2jt kost with its note", in.InBudget)
	}
	if again := tap(t, c, confirm, "Add to Inbox"); again.Text != "That form is no longer open. Send /add to start again." {
		t.Errorf("a second save = %q", again.Text)
	}
}

func TestAddAsksAgainOnABadNumberAndEndsOnACommandOrCancel(t *testing.T) {
	tr, _, c := setup(t)
	ctx := context.Background()
	c.Answer(ctx, "/add")
	if bad := c.Answer(ctx, "12345"); !strings.HasPrefix(bad.Text, "That isn't an Indonesian mobile number. Add listing, step 1 of 4:") {
		t.Errorf("a bad number = %q, want the same step again", bad.Text)
	}
	if typed := c.Answer(ctx, "/inbox"); !strings.HasPrefix(typed.Text, "Add listing cancelled.\n\nInbox at Rp") {
		t.Errorf("/inbox mid-form = %q, want the form ended and the inbox shown", typed.Text)
	}
	if after := c.Answer(ctx, "081234567890"); !strings.HasPrefix(after.Text, "Commands:") {
		t.Errorf("a number after the form ended = %q, want the command list", after.Text)
	}

	first := c.Answer(ctx, "/add")
	if cancelled := tap(t, c, first, "Cancel"); cancelled.Text != "Add listing cancelled." {
		t.Errorf("Cancel = %q", cancelled.Text)
	}

	c.Answer(ctx, "/add")
	c.Answer(ctx, "081111111111")
	if typed := c.Answer(ctx, "kontrakan"); !strings.HasPrefix(typed.Text, "Step 3 of 4:") {
		t.Errorf("a typed house type = %q, want step 3", typed.Text)
	}
	c.Answer(ctx, "1jt")
	oldConfirm := c.Answer(ctx, "rumah lama")
	c.Answer(ctx, "/add")
	c.Answer(ctx, "082222222222")
	if stale := tap(t, c, oldConfirm, "Add to Inbox"); stale.Text != "That form is no longer open. Send /add to start again." {
		t.Errorf("an earlier form's Add to Inbox = %q", stale.Text)
	}
	if in, err := tr.Inbox(ctx, 1_300_000); err != nil || len(in.InBudget)+len(in.UnknownPrice) != 0 {
		t.Errorf("inbox after the stale tap = %+v, %v; want nothing added", in, err)
	}
}

func TestAddSaysWhenTheInboxCannotShowTheNumber(t *testing.T) {
	tr, _, c := setup(t)
	ctx := context.Background()
	if err := tr.RecordKnownChats(ctx, []tracker.Phone{mustPhone(t, "081111111111")}); err != nil {
		t.Fatal(err)
	}
	if err := tr.AddListing(ctx, tracker.Listing{Phone: mustPhone(t, "083333333333"), Source: "manual", HouseType: tracker.Kost}); err != nil {
		t.Fatal(err)
	}
	if err := tr.Approve(ctx, mustPhone(t, "083333333333")); err != nil {
		t.Fatal(err)
	}
	add := func(number, price string) telegram.Reply {
		c.Answer(ctx, "/add")
		r := tap(t, c, c.Answer(ctx, number), "Kontrakan")
		if price == "" {
			r = tap(t, c, r, "No price")
		} else {
			r = c.Answer(ctx, price)
		}
		return tap(t, c, tap(t, c, r, "No note"), "Add to Inbox")
	}

	for number, want := range map[string]string{
		"081111111111": "+6281111111111 already chats with you, so it is now a Contact reached by you, with no Opener.",
		"083333333333": "Added the listing to +6283333333333, which is already a Contact (queued).",
	} {
		if got := add(number, ""); got.Text != want || len(got.Buttons) != 0 {
			t.Errorf("adding %s = %q with %q, want %q", number, got.Text, labels(got), want)
		}
	}
	if got := add("082222222222", "2jt"); got.Text != "Added +6282222222222. Its price is over the Budget of Rp 1.300.000, so the Inbox hides it." || len(got.Buttons) != 0 {
		t.Errorf("adding an over-budget number = %q with %q", got.Text, labels(got))
	}
}
