package dashboard

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log"
	"maps"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

//go:embed templates.html
var templateFS embed.FS

var wib = time.FixedZone("WIB", 7*60*60)

type dashboard struct {
	tracker *tracker.Tracker
	curator *tracker.Curator
	budget  int64
	pages   *template.Template
}

// New serves the Inbox, Checked, Curation, manual listings, and live conversations at a default budget, refusing cross-site form posts.
func New(tr *tracker.Tracker, budget int64, curator *tracker.Curator) (http.Handler, error) {
	if budget <= 0 {
		return nil, errors.New("dashboard budget must be positive")
	}
	if curator == nil {
		return nil, errors.New("the dashboard needs the curator")
	}
	pages, err := template.New("").Funcs(template.FuncMap{
		"rupiah":   rupiah,
		"price":    priceText,
		"when":     func(t time.Time) string { return t.In(wib).Format("2 Jan 15:04") },
		"clock":    func(t time.Time) string { return t.In(wib).Format("15:04") },
		"waLink":   func(p tracker.Phone) string { return "https://wa.me/" + strings.TrimPrefix(p.String(), "+") },
		"mapsLink": mapsLink,
		"incoming": func(d tracker.Direction) bool { return d == tracker.Incoming },
	}).ParseFS(templateFS, "templates.html")
	if err != nil {
		return nil, err
	}
	d := &dashboard{tracker: tr, curator: curator, budget: budget, pages: pages}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", d.inbox)
	mux.HandleFunc("POST /approve", func(w http.ResponseWriter, r *http.Request) { d.eachPhone(w, r, d.tracker.Approve) })
	mux.HandleFunc("POST /skip", func(w http.ResponseWriter, r *http.Request) { d.eachPhone(w, r, d.tracker.Skip) })
	mux.HandleFunc("POST /link-only/{id}/done", d.markDone)
	mux.HandleFunc("GET /checked", d.checked)
	mux.HandleFunc("POST /checked/undo", d.undo)
	mux.HandleFunc("POST /checked/delete", d.deleteChecked)
	mux.HandleFunc("GET /curation", d.curation)
	mux.HandleFunc("POST /curation/switch", d.switchSource)
	mux.HandleFunc("POST /curation/run", d.curateNow)
	mux.HandleFunc("GET /listings/new", d.newListing)
	mux.HandleFunc("POST /listings", d.addListing)
	mux.HandleFunc("GET /conversations", d.conversations)
	mux.HandleFunc("GET /conversations/{phone}", d.conversation)
	mux.HandleFunc("GET /events", d.events)
	return http.NewCrossOriginProtection().Handler(mux), nil
}

// Listen binds addr after checking that it is a loopback or private address, such as a VPN IP.
func Listen(addr string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("dashboard address %q: %w", addr, err)
	}
	if ip := net.ParseIP(host); ip == nil || !(ip.IsLoopback() || ip.IsPrivate()) {
		return nil, fmt.Errorf("dashboard address %q must be a loopback or private IP such as 127.0.0.1 or a VPN IP", addr)
	}
	return net.Listen("tcp", addr)
}

// Where names who can open the dashboard at addr: the local machine for a loopback address, VPN devices otherwise.
func Where(addr net.Addr) string {
	if tcp, ok := addr.(*net.TCPAddr); ok && tcp.IP.IsLoopback() {
		return "the local machine"
	}
	return "other devices over the VPN"
}

func (d *dashboard) render(w http.ResponseWriter, status int, page string, data any) {
	var b strings.Builder
	if err := d.pages.ExecuteTemplate(&b, page, data); err != nil {
		log.Printf("render %s: %v", page, err)
		http.Error(w, "the page failed to render; see the tracker log", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprint(w, b.String())
}

func (d *dashboard) fail(w http.ResponseWriter, err error) {
	log.Printf("dashboard: %v", err)
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

// perPage is how many cards one section of the Inbox or Checked shows at a time.
const perPage = 5

// page is one page of a section: its items, where they sit among all of them, and links to the pages around it.
type page[T any] struct {
	Items              []T
	Total, First, Last int
	Prev, Next         string
}

// pageOf cuts items to the page that query names under key; a page past the end is the last page,
// and links keep every other query value and return to the section with the id anchor.
func pageOf[T any](items []T, query url.Values, key, anchor string) page[T] {
	pages := max(1, (len(items)+perPage-1)/perPage)
	n, err := strconv.Atoi(query.Get(key))
	if err != nil || n < 1 {
		n = 1
	}
	n = min(n, pages)
	start, end := (n-1)*perPage, min(n*perPage, len(items))
	link := func(to int) string {
		q := maps.Clone(query)
		q.Set(key, strconv.Itoa(to))
		return "?" + q.Encode() + "#" + anchor
	}
	p := page[T]{Items: items[start:end], Total: len(items), First: start + 1, Last: end}
	if n > 1 {
		p.Prev = link(n - 1)
	}
	if n < pages {
		p.Next = link(n + 1)
	}
	return p
}

type inboxPage struct {
	Budget       int64
	InBudget     page[tracker.InboxEntry]
	UnknownPrice page[tracker.InboxEntry]
	LinkOnly     page[tracker.Listing]
	Errors       []string
}

func (d *dashboard) inbox(w http.ResponseWriter, r *http.Request) {
	budget := d.budget
	if raw := r.URL.Query().Get("budget"); raw != "" {
		p, err := parsePrice(raw)
		if err != nil || p == 0 {
			http.Error(w, fmt.Sprintf("budget %q is not a rupiah amount", raw), http.StatusBadRequest)
			return
		}
		budget = p
	}
	d.showInbox(w, r, budget, nil)
}

func (d *dashboard) showInbox(w http.ResponseWriter, r *http.Request, budget int64, problems []string) {
	in, err := d.tracker.Inbox(r.Context(), budget)
	if err != nil {
		d.fail(w, err)
		return
	}
	status := http.StatusOK
	if len(problems) > 0 {
		status = http.StatusBadRequest
	}
	q := r.URL.Query()
	d.render(w, status, "inbox", inboxPage{
		Budget:       budget,
		InBudget:     pageOf(in.InBudget, q, "in_budget", "in-budget"),
		UnknownPrice: pageOf(in.UnknownPrice, q, "unknown_price", "unknown-price"),
		LinkOnly:     pageOf(in.LinkOnly, q, "link_only", "link-only"),
		Errors:       problems,
	})
}

// eachPhone applies act to every selected Inbox number.
func (d *dashboard) eachPhone(w http.ResponseWriter, r *http.Request, act func(context.Context, tracker.Phone) error) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	budget := d.budget
	if b, err := strconv.ParseInt(r.PostForm.Get("budget"), 10, 64); err == nil && b > 0 {
		budget = b
	}
	var problems []string
	for _, raw := range r.PostForm["phone"] {
		phone, err := tracker.ParsePhone(raw)
		if err == nil {
			err = act(r.Context(), phone)
		}
		if err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		d.showInbox(w, r, budget, problems)
		return
	}
	http.Redirect(w, r, "/?budget="+strconv.FormatInt(budget, 10), http.StatusSeeOther)
}

func (d *dashboard) markDone(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "unknown listing", http.StatusNotFound)
		return
	}
	if err := d.tracker.MarkDone(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	budget := d.budget
	if b, err := strconv.ParseInt(r.FormValue("budget"), 10, 64); err == nil && b > 0 {
		budget = b
	}
	http.Redirect(w, r, "/?budget="+strconv.FormatInt(budget, 10), http.StatusSeeOther)
}

type checkedPage struct {
	Skipped page[tracker.InboxEntry]
	Done    page[tracker.Listing]
	Errors  []string
}

func (d *dashboard) checked(w http.ResponseWriter, r *http.Request) {
	d.showChecked(w, r, nil)
}

func (d *dashboard) showChecked(w http.ResponseWriter, r *http.Request, problems []string) {
	c, err := d.tracker.Checked(r.Context())
	if err != nil {
		d.fail(w, err)
		return
	}
	status := http.StatusOK
	if len(problems) > 0 {
		status = http.StatusBadRequest
	}
	q := r.URL.Query()
	d.render(w, status, "checked", checkedPage{Skipped: pageOf(c.Skipped, q, "checked_skipped", "skipped"), Done: pageOf(c.Done, q, "checked_done", "done"), Errors: problems})
}

func (d *dashboard) undo(w http.ResponseWriter, r *http.Request) {
	var err error
	if raw := r.FormValue("unskip"); raw != "" {
		var phone tracker.Phone
		if phone, err = tracker.ParsePhone(raw); err == nil {
			err = d.tracker.Unskip(r.Context(), phone)
		}
	} else {
		var id int64
		if id, err = strconv.ParseInt(r.FormValue("reopen"), 10, 64); err == nil {
			err = d.tracker.Reopen(r.Context(), id)
		}
	}
	if err != nil {
		d.showChecked(w, r, []string{err.Error()})
		return
	}
	http.Redirect(w, r, "/checked", http.StatusSeeOther)
}

func (d *dashboard) deleteChecked(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var (
		phones   []tracker.Phone
		ids      []int64
		problems []string
	)
	for _, raw := range r.PostForm["phone"] {
		p, err := tracker.ParsePhone(raw)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		phones = append(phones, p)
	}
	for _, raw := range r.PostForm["listing"] {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			problems = append(problems, fmt.Sprintf("listing %q is not an id", raw))
			continue
		}
		ids = append(ids, id)
	}
	if len(problems) == 0 && len(phones)+len(ids) == 0 {
		problems = append(problems, "Select something to delete.")
	}
	if len(problems) == 0 {
		if err := d.tracker.DeleteChecked(r.Context(), phones, ids); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		d.showChecked(w, r, problems)
		return
	}
	http.Redirect(w, r, "/checked", http.StatusSeeOther)
}

type curationPage struct {
	Sources []tracker.SourceState
	Last    tracker.CurationRun
	HasLast bool
	Errors  []string
}

func (d *dashboard) curation(w http.ResponseWriter, r *http.Request) {
	sources, err := d.curator.Sources(r.Context())
	if err != nil {
		d.fail(w, err)
		return
	}
	last, ok := d.curator.Last()
	var problems []string
	if p := r.URL.Query().Get("problem"); p != "" {
		problems = append(problems, p)
	}
	d.render(w, http.StatusOK, "curation", curationPage{Sources: sources, Last: last, HasLast: ok, Errors: problems})
}

// backToCuration redirects to the Curation page, with the problem when there was one, so a reload never posts again.
func backToCuration(w http.ResponseWriter, r *http.Request, problem string) {
	target := "/curation"
	if problem != "" {
		target += "?problem=" + url.QueryEscape(problem)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (d *dashboard) switchSource(w http.ResponseWriter, r *http.Request) {
	on, err := strconv.ParseBool(r.FormValue("on"))
	if err == nil {
		err = d.curator.Switch(r.Context(), r.FormValue("source"), on)
	}
	if err != nil {
		backToCuration(w, r, err.Error())
		return
	}
	backToCuration(w, r, "")
}

func (d *dashboard) curateNow(w http.ResponseWriter, r *http.Request) {
	_, err := d.curator.Start()
	switch {
	case errors.Is(err, tracker.ErrNoSourceOn):
		backToCuration(w, r, "Every source is off. Turn one on, then press Curate now.")
	case err != nil:
		backToCuration(w, r, err.Error())
	default:
		backToCuration(w, r, "")
	}
}

type listingForm struct {
	Phone, HouseType, Price, Note string
	Error                         string
}

func (d *dashboard) newListing(w http.ResponseWriter, r *http.Request) {
	d.render(w, http.StatusOK, "new-listing", listingForm{HouseType: "kost"})
}

func (d *dashboard) addListing(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	form := listingForm{
		Phone:     r.PostForm.Get("phone"),
		HouseType: r.PostForm.Get("house_type"),
		Price:     r.PostForm.Get("price"),
		Note:      strings.TrimSpace(r.PostForm.Get("note")),
	}
	listing, err := form.listing()
	if err == nil {
		err = d.tracker.AddListing(r.Context(), listing)
	}
	if err != nil {
		form.Error = err.Error()
		d.render(w, http.StatusBadRequest, "new-listing", form)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (f listingForm) listing() (tracker.Listing, error) {
	phone, err := tracker.ParsePhone(f.Phone)
	if err != nil {
		return tracker.Listing{}, err
	}
	houseType, err := tracker.ParseHouseType(f.HouseType)
	if err != nil {
		return tracker.Listing{}, err
	}
	price, err := parsePrice(f.Price)
	if err != nil {
		return tracker.Listing{}, err
	}
	return tracker.Listing{Phone: phone, Source: "manual", HouseType: houseType, Price: price, Note: f.Note}, nil
}

func (d *dashboard) conversations(w http.ResponseWriter, r *http.Request) {
	contacts, err := d.tracker.Contacts(r.Context())
	if err != nil {
		d.fail(w, err)
		return
	}
	d.render(w, http.StatusOK, "conversations", contacts)
}

func (d *dashboard) conversation(w http.ResponseWriter, r *http.Request) {
	phone, err := tracker.ParsePhone(r.PathValue("phone"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	c, err := d.tracker.Conversation(r.Context(), phone)
	if err != nil {
		d.fail(w, err)
		return
	}
	d.render(w, http.StatusOK, "conversation", c)
}

func (d *dashboard) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	changes, stop := d.tracker.Changes()
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()
	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case phone := <-changes:
			fmt.Fprintf(w, "event: change\ndata: %s\n\n", phone)
		case <-heartbeat.C:
			fmt.Fprint(w, ": heartbeat\n\n")
		}
		flusher.Flush()
	}
}

// parsePrice reads rupiah amounts such as "1.300.000" or "1,3jt"; empty means unknown.
func parsePrice(raw string) (int64, error) {
	s := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), " ", ""))
	if s == "" {
		return 0, nil
	}
	s = strings.TrimPrefix(s, "rp")
	var rupiah int64
	if number, ok := strings.CutSuffix(s, "juta"); ok || strings.HasSuffix(s, "jt") {
		if !ok {
			number = strings.TrimSuffix(s, "jt")
		}
		millions, err := strconv.ParseFloat(strings.ReplaceAll(number, ",", "."), 64)
		if err != nil {
			return 0, fmt.Errorf("price %q is not a rupiah amount", raw)
		}
		rupiah = int64(math.Round(millions * 1_000_000))
	} else {
		n, err := strconv.ParseInt(strings.NewReplacer(".", "", ",", "").Replace(s), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("price %q is not a rupiah amount", raw)
		}
		rupiah = n
	}
	if rupiah <= 0 {
		return 0, fmt.Errorf("price %q must be above zero", raw)
	}
	return rupiah, nil
}

func rupiah(n int64) string {
	digits := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, c := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func priceText(p int64) string {
	if p == 0 {
		return "price unknown"
	}
	return "Rp " + rupiah(p)
}

func mapsLink(l tracker.Location) string {
	if l.MapsURL != "" {
		return l.MapsURL
	}
	return "https://maps.google.com/?q=" + url.QueryEscape(fmt.Sprintf("%f,%f", l.Coordinates.Lat, l.Coordinates.Lng))
}
