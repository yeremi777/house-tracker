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

	"house-tracker/internal/dashboard"
	"house-tracker/internal/telegram"
	"house-tracker/internal/tracker"
	"house-tracker/internal/whatsapp"
)

const usage = `usage:
  tracker [-config config.json] pair <your number>            link your WhatsApp as a device
  tracker [-config config.json] send <number> <kost|kontrakan> queue an Opener
  tracker [-config config.json] run                            send queued Openers and watch replies

run reads TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID from the environment.`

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
	case args[0] == "run" && len(args) == 1:
		return run(ctx, db, tr, cfg)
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

func run(ctx context.Context, db *sql.DB, tr *tracker.Tracker, cfg config) error {
	policy := cfg.policy()
	bot, err := telegram.New("https://api.telegram.org", os.Getenv("TELEGRAM_BOT_TOKEN"), os.Getenv("TELEGRAM_CHAT_ID"))
	if err != nil {
		return err
	}
	pages, err := dashboard.New(tr, cfg.Dashboard.Budget)
	if err != nil {
		return err
	}
	listener, err := dashboard.Listen(cfg.Dashboard.Address)
	if err != nil {
		return err
	}
	site := &http.Server{Handler: pages, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := site.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			log.Printf("dashboard stopped: %v", err)
		}
	}()
	defer site.Close()
	log.Printf("dashboard at http://%s", listener.Addr())
	wa, err := whatsapp.Open(ctx, db)
	if err != nil {
		return err
	}
	runner, err := tracker.NewRunner(tr, wa, bot, policy)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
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

func sendLoop(ctx context.Context, r *tracker.Runner, poll time.Duration) {
	for {
		next, err := r.SendNext(ctx)
		if err != nil {
			log.Printf("send opener: %v", err)
			next = time.Now().Add(poll)
		}
		// Go timers stop while the laptop sleeps, so long waits are taken in poll-sized steps.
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
