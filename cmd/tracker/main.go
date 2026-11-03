package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	"github.com/yeremi777/house-tracker/internal/commands"
	"github.com/yeremi777/house-tracker/internal/dashboard"
	"github.com/yeremi777/house-tracker/internal/llm"
	"github.com/yeremi777/house-tracker/internal/places"
	"github.com/yeremi777/house-tracker/internal/social"
	"github.com/yeremi777/house-tracker/internal/telegram"
	"github.com/yeremi777/house-tracker/internal/tracker"
	"github.com/yeremi777/house-tracker/internal/whatsapp"
)

const usage = `usage:
  tracker [-config config.json] pair <your number>               link your WhatsApp as a device
  tracker [-config config.json] send <number> <kost|kontrakan>    queue an Opener
  tracker [-config config.json] run [--limit facebook=30,...]     curate listings, send queued Openers, watch replies

run reads TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID, SCRAPER_TOKEN with LLM_API_KEY for the facebook and
threads sources, and GOOGLE_PLACES_API_KEY for the maps source, from the environment.`

func main() {
	configPath := flag.String("config", "config.json", "path to the settings file")
	flag.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := dispatch(ctx, *configPath, flag.Args()); err != nil {
		log.Print(err)
		stop()
		os.Exit(1)
	}
}

func dispatch(ctx context.Context, configPath string, args []string) error {
	if len(args) == 0 {
		flag.Usage()
		return errors.New("no command given")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", "file:"+cfg.Database+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return err
	}
	defer db.Close()
	tr, err := tracker.Open(ctx, db, systemClock{})
	if err != nil {
		return err
	}
	switch {
	case args[0] == "pair" && len(args) == 2:
		return pair(ctx, db, tr, args[1])
	case args[0] == "send" && len(args) == 3:
		return send(ctx, tr, args[1], args[2])
	case args[0] == "run":
		return run(ctx, db, tr, cfg, args[1:])
	}
	flag.Usage()
	return fmt.Errorf("unknown command %q", args)
}

func pair(ctx context.Context, db *sql.DB, tr *tracker.Tracker, number string) error {
	phone, err := tracker.ParsePhone(number)
	if err != nil {
		return err
	}
	wa, err := whatsapp.Open(ctx, db)
	if err != nil {
		return err
	}
	err = wa.Pair(ctx, phone, tr, func(code string) {
		fmt.Printf("On your phone: WhatsApp > Linked devices > Link a device > Link with phone number instead, then enter %s\n", code)
		fmt.Println("After the code is accepted, pairing waits for your chat history; this takes up to a few minutes.")
	})
	if err != nil {
		return err
	}
	fmt.Println("Linked. Start the tracker with `tracker run`.")
	return nil
}

func send(ctx context.Context, tr *tracker.Tracker, number, houseType string) error {
	phone, err := tracker.ParsePhone(number)
	if err != nil {
		return err
	}
	ht, err := tracker.ParseHouseType(houseType)
	if err != nil {
		return err
	}
	if err := tr.AddListing(ctx, tracker.Listing{Phone: phone, Source: "manual", HouseType: ht}); err != nil {
		return err
	}
	if err := tr.Approve(ctx, phone); err != nil {
		return err
	}
	fmt.Printf("Queued %s. `tracker run` sends the Opener inside the send window.\n", phone)
	return nil
}

func run(ctx context.Context, db *sql.DB, tr *tracker.Tracker, cfg config, args []string) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	limitFlag := flags.String("limit", "", "new posts per source, such as facebook=10,threads=10 (default from config)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	limits, err := parseLimits(*limitFlag, cfg.Curation.Limits)
	if err != nil {
		return err
	}
	sources, classifier, err := curationSources(cfg)
	if err != nil {
		return err
	}
	policy := cfg.policy()
	bot, err := telegram.New("https://api.telegram.org", os.Getenv("TELEGRAM_BOT_TOKEN"), os.Getenv("TELEGRAM_CHAT_ID"))
	if err != nil {
		return err
	}
	pages, err := dashboard.New(tr, cfg.Dashboard.Budget)
	if err != nil {
		return err
	}
	if len(cfg.Dashboard.Addresses) == 0 {
		return errors.New("config: dashboard.addresses needs at least one address")
	}
	site := &http.Server{Handler: pages, ReadHeaderTimeout: 10 * time.Second}
	defer site.Close()
	var links []commands.DashboardLink
	for _, addr := range cfg.Dashboard.Addresses {
		listener, err := dashboard.Listen(addr)
		if err != nil {
			return err
		}
		go func() {
			if err := site.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
				log.Printf("dashboard on %s stopped: %v", addr, err)
			}
		}()
		link := commands.DashboardLink{Where: dashboard.Where(listener.Addr()), URL: "http://" + listener.Addr().String()}
		log.Printf("dashboard on %s: %s", link.Where, link.URL)
		links = append(links, link)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	answers, err := commands.New(tr, cfg.Dashboard.Budget, links)
	if err != nil {
		return err
	}
	menu := make([]telegram.Command, 0, len(answers.Menu()))
	for _, m := range answers.Menu() {
		menu = append(menu, telegram.Command{Name: m.Command, Description: m.Description})
	}
	go bot.Listen(ctx, menu, answers.Answer)
	readUnclassified(ctx, tr, classifier)
	curate(ctx, tr, sources, limits, time.Duration(cfg.Curation.MaxAge), classifier)
	if tracked, err := tr.TrackKnownLandlords(ctx); err != nil {
		log.Printf("track existing chats with a listing: %v", err)
	} else if tracked > 0 {
		log.Printf("%d existing chats have a listing and are now tracked as contacts by you", tracked)
	}
	wa, err := whatsapp.Open(ctx, db)
	if err != nil {
		return err
	}
	runner, err := tracker.NewRunner(tr, wa, bot, policy)
	if err != nil {
		return err
	}
	err = wa.Run(ctx, tr, runner, func() {
		log.Print("connected to whatsapp; Ctrl+C stops the tracker")
		go sendLoop(ctx, runner, policy.PollInterval)
		go remindLoop(ctx, runner)
	})
	if err != nil && !errors.Is(err, tracker.ErrLoggedOut) {
		if notifyErr := bot.Notify(context.Background(), "tracker stopped: "+err.Error()); notifyErr != nil {
			log.Printf("alert that the tracker stopped: %v", notifyErr)
		}
	}
	return err
}

// curationSources builds the enabled Sources in curation order and the post classifier.
func curationSources(cfg config) ([]tracker.Source, tracker.Classifier, error) {
	var sources []tracker.Source
	classifier, err := postClassifier(cfg)
	if err != nil {
		return nil, nil, err
	}
	token := os.Getenv("SCRAPER_TOKEN")
	if socialOn("facebook", len(cfg.Facebook.Groups) > 0, "facebook.groups", token, classifier) {
		fb, err := social.NewFacebook("https://api.apify.com", token, cfg.Facebook.Groups, cfg.Facebook.PostsPerGroup)
		if err != nil {
			return nil, nil, fmt.Errorf("facebook source: %w", err)
		}
		sources = append(sources, fb)
	}
	if socialOn("threads", len(cfg.Threads.Keywords) > 0, "threads.keywords", token, classifier) {
		th, err := social.NewThreads("https://api.apify.com", token, cfg.Threads.Keywords, cfg.Threads.PostsPerKeyword)
		if err != nil {
			return nil, nil, fmt.Errorf("threads source: %w", err)
		}
		sources = append(sources, th)
	}
	mapsSrc, err := mapsSource(cfg)
	if err != nil {
		return nil, nil, err
	}
	if mapsSrc != nil {
		sources = append(sources, mapsSrc)
	}
	return sources, classifier, nil
}

func mapsSource(cfg config) (*places.Source, error) {
	key := os.Getenv("GOOGLE_PLACES_API_KEY")
	if key == "" {
		log.Print("maps source off: GOOGLE_PLACES_API_KEY is not set")
		return nil, nil
	}
	var queries []places.Query
	for _, raw := range cfg.Maps.HouseTypes {
		houseType, err := tracker.ParseHouseType(raw)
		if err != nil {
			return nil, fmt.Errorf("maps house_types: %w", err)
		}
		for _, area := range cfg.Maps.Areas {
			queries = append(queries, places.Query{HouseType: houseType, Area: area})
		}
	}
	src, err := places.New("https://places.googleapis.com", key, queries)
	if err != nil {
		return nil, fmt.Errorf("maps source: %w", err)
	}
	return src, nil
}

// postClassifier is nil when LLM_API_KEY is not set, which switches the social Sources off.
func postClassifier(cfg config) (tracker.Classifier, error) {
	key := os.Getenv("LLM_API_KEY")
	if key == "" {
		return nil, nil
	}
	c, err := llm.New(cfg.LLM.BaseURL, key, cfg.LLM.Model)
	if err != nil {
		return nil, fmt.Errorf("llm: %w", err)
	}
	return c, nil
}

// socialOn reports whether a social Source can run and logs why when it cannot.
func socialOn(name string, configured bool, setting, token string, classifier tracker.Classifier) bool {
	switch {
	case !configured:
		log.Printf("%s source off: no %s in the config", name, setting)
	case token == "":
		log.Printf("%s source off: SCRAPER_TOKEN is not set", name)
	case classifier == nil:
		log.Printf("%s source off: LLM_API_KEY is not set", name)
	default:
		return true
	}
	return false
}

// readUnclassified gives the classifier another try at the Listings an earlier run could not read.
func readUnclassified(ctx context.Context, tr *tracker.Tracker, classifier tracker.Classifier) {
	report, err := tr.ReadUnclassified(ctx, classifier)
	if report.Read > 0 {
		log.Printf("unclassified listings read again: %d read, %d kept, %d dropped", report.Read, report.Kept, report.Dropped)
	}
	if err != nil {
		log.Printf("reading unclassified listings stopped; the rest wait for the next run: %v", err)
	}
}

// curate runs one Curation per Source; a failing Source is logged and the others still run.
func curate(ctx context.Context, tr *tracker.Tracker, sources []tracker.Source, limits map[string]int, maxAge time.Duration, classifier tracker.Classifier) {
	for _, src := range sources {
		limit := limits[src.Name()]
		if limit < 1 {
			log.Printf("curation %s skipped: no limit configured", src.Name())
			continue
		}
		report, err := tr.Curate(ctx, src, limit, maxAge, classifier)
		log.Printf("curation %s: %d fetched, %d new, %d listings, %d link-only, %d unclassified, %d duplicates, %d older than %s",
			report.Source, report.Fetched, report.New, report.Listings, report.LinkOnly, report.Unclassified, report.Duplicates, report.Old, maxAge)
		if report.ClassifyError != nil {
			log.Printf("curation %s: classifier failed, so its posts are unclassified in the inbox: %v", src.Name(), report.ClassifyError)
		}
		if err != nil {
			log.Printf("curation %s stopped early: %v", src.Name(), err)
		}
	}
}

func sendLoop(ctx context.Context, r *tracker.Runner, poll time.Duration) {
	for {
		next, err := r.SendNext(ctx)
		if err != nil {
			log.Printf("send opener: %v", err)
			next = time.Now().Add(poll)
		}
		// Go timers pause while the laptop sleeps, so waits run in poll-sized steps.
		if sleep(ctx, min(time.Until(next), poll)) != nil {
			return
		}
	}
}

func remindLoop(ctx context.Context, r *tracker.Runner) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := r.Remind(ctx); err != nil {
				log.Printf("remind: %v", err)
			}
		}
	}
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

func (systemClock) Sleep(ctx context.Context, d time.Duration) error {
	return sleep(ctx, d)
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
