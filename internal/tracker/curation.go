package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// SourceItem is one post or place from a Source. A Source that reads its own Listings sets Listing;
// a Source of free-text posts sets Post and leaves the reading to Curate. Neither means no WhatsApp number.
type SourceItem struct {
	ID      string
	Listing *Listing
	Post    *Post
}

// Post is a free-text social media post.
type Post struct {
	Text string
	URL  string
}

type Kind string

const (
	KindOffer  Kind = "offer"
	KindSeeker Kind = "seeker"
	KindOther  Kind = "other"
)

// PostToClassify is a post with the Indonesian mobile numbers found in its text.
type PostToClassify struct {
	Text   string
	Phones []Phone
}

// Classification is what a Classifier read from one post; zero fields mean the post did not say.
type Classification struct {
	Kind       Kind
	HouseType  HouseType
	Price      *Price
	Area       string
	OwnerPhone Phone
}

// Classifier reads posts in one batch and returns one Classification per post, in order.
type Classifier interface {
	Classify(ctx context.Context, posts []PostToClassify) ([]Classification, error)
}

// Source pages through its items, newest first where the Source has an order, older pages after.
type Source interface {
	Name() string
	// Page returns the items at cursor ("" for the first page) and the cursor of the next page ("" at the end).
	Page(ctx context.Context, cursor string) (items []SourceItem, next string, err error)
}

// CurationReport counts what one Curation of one Source did; ClassifyError is the last classifier failure, if any.
type CurationReport struct {
	Source        string
	Fetched       int
	New           int
	Listings      int
	LinkOnly      int
	Unclassified  int
	ClassifyError error
}

const classifyBatch = 10

type pendingPost struct {
	id     string
	post   Post
	phones []Phone
}

// Curate takes up to limit unseen Source items from src, fetching at most five times limit,
// and reads posts with phone numbers through classifier in batches of at most ten.
func (t *Tracker) Curate(ctx context.Context, src Source, limit int, classifier Classifier) (CurationReport, error) {
	report := CurationReport{Source: src.Name()}
	if limit < 1 {
		return report, fmt.Errorf("curation limit for %s must be at least 1", report.Source)
	}
	var batch []pendingPost
	flush := func() error {
		err := t.classifyAndRecord(ctx, &report, classifier, batch)
		batch = nil
		return err
	}
	ceiling := 5 * limit
	cursor := ""
	for report.New < limit && report.Fetched < ceiling {
		items, next, err := src.Page(ctx, cursor)
		if err != nil {
			return report, errors.Join(fmt.Errorf("curate %s: %w", report.Source, err), flush())
		}
		for _, item := range items {
			if report.New == limit || report.Fetched == ceiling {
				break
			}
			report.Fetched++
			if item.ID == "" {
				return report, errors.Join(fmt.Errorf("%s returned an item without an id", report.Source), flush())
			}
			seen, err := t.isSeen(ctx, report.Source, item.ID)
			if err != nil {
				return report, errors.Join(err, flush())
			}
			if seen || slices.ContainsFunc(batch, func(p pendingPost) bool { return p.id == item.ID }) {
				continue
			}
			report.New++
			if item.Post == nil {
				outcome := "no_phone"
				if item.Listing != nil {
					outcome = "listing"
				}
				if err := t.recordItem(ctx, &report, item.ID, outcome, item.Listing); err != nil {
					return report, errors.Join(err, flush())
				}
				continue
			}
			if strings.TrimSpace(item.Post.Text) == "" {
				if err := t.recordItem(ctx, &report, item.ID, "no_phone", nil); err != nil {
					return report, errors.Join(err, flush())
				}
				continue
			}
			batch = append(batch, pendingPost{id: item.ID, post: *item.Post, phones: phonesIn(item.Post.Text)})
			if len(batch) == classifyBatch {
				if err := flush(); err != nil {
					return report, err
				}
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	return report, flush()
}

// classifyAndRecord reads a batch of posts; when the classifier is missing or fails, every post in the batch is unclassified.
func (t *Tracker) classifyAndRecord(ctx context.Context, report *CurationReport, classifier Classifier, batch []pendingPost) error {
	if len(batch) == 0 {
		return nil
	}
	var results []Classification
	if classifier != nil {
		inputs := make([]PostToClassify, len(batch))
		for i, p := range batch {
			inputs[i] = PostToClassify{Text: p.post.Text, Phones: p.phones}
		}
		var err error
		results, err = classifier.Classify(ctx, inputs)
		if err == nil && len(results) != len(batch) {
			err = fmt.Errorf("classifier returned %d results for %d posts", len(results), len(batch))
		}
		if err != nil {
			report.ClassifyError = err
			results = nil
		}
	}
	for i, p := range batch {
		var c *Classification
		if results != nil {
			c = &results[i]
		}
		outcome, listing := reading(p, c)
		if outcome == "unclassified" {
			report.Unclassified++
		}
		if err := t.recordItem(ctx, report, p.id, outcome, listing); err != nil {
			return err
		}
	}
	return nil
}

// reading turns a post and its Classification (nil when unread) into an outcome and, for offers and unread posts,
// a Listing; a post without a number gives a Listing with a zero Phone, which is a Link-only Listing.
// A post that does not say kost or kontrakan is read as kost, since an Opener has to name one.
func reading(p pendingPost, c *Classification) (string, *Listing) {
	listing := &Listing{HouseType: Kost, URL: p.post.URL, Note: p.post.Text}
	if len(p.phones) > 0 {
		listing.Phone = p.phones[0]
	}
	if c == nil || (c.Kind != KindOffer && c.Kind != KindSeeker && c.Kind != KindOther) {
		listing.Note = "[unclassified] " + p.post.Text
		return "unclassified", listing
	}
	if c.Kind != KindOffer {
		return string(c.Kind), nil
	}
	if slices.Contains(p.phones, c.OwnerPhone) {
		listing.Phone = c.OwnerPhone
	}
	if c.HouseType != (HouseType{}) {
		listing.HouseType = c.HouseType
	}
	if c.Price != nil && c.Price.Min > 0 && (c.Price.Max == 0 || c.Price.Max >= c.Price.Min) {
		listing.Price = c.Price
	}
	listing.Area = c.Area
	if listing.Phone == (Phone{}) {
		return "no_phone", listing
	}
	return "listing", listing
}

var (
	phoneInText = regexp.MustCompile(`(?:\+62|62|0)[\s.\-]*8[\d\s.\-]{7,16}\d`)
	lastGroup   = regexp.MustCompile(`[\s.\-]+\d+$`)
)

// phonesIn finds the distinct Indonesian mobile numbers written in text, in order.
// A match that runs into following digits, as in "0812 3456 7890 15 menit", drops trailing digit groups until it reads.
func phonesIn(text string) []Phone {
	var phones []Phone
	for _, raw := range phoneInText.FindAllString(text, -1) {
		for candidate := raw; candidate != ""; candidate = lastGroup.ReplaceAllString(candidate, "") {
			if p, err := ParsePhone(candidate); err == nil {
				if !slices.Contains(phones, p) {
					phones = append(phones, p)
				}
				break
			}
			if !lastGroup.MatchString(candidate) {
				break
			}
		}
	}
	return phones
}

func (t *Tracker) isSeen(ctx context.Context, source, id string) (bool, error) {
	var seen bool
	err := t.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM source_item WHERE source = ? AND external_id = ?)`, source, id).Scan(&seen)
	if err != nil {
		return false, fmt.Errorf("look up %s item %s: %w", source, id, err)
	}
	return seen, nil
}

// recordItem stores an item's outcome together with its Listing, or its Link-only Listing when the Listing has no Phone.
func (t *Tracker) recordItem(ctx context.Context, report *CurationReport, id, outcome string, listing *Listing) error {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO source_item (source, external_id, outcome, seen_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		report.Source, id, outcome, t.clock.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("record %s item %s: %w", report.Source, id, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	linkOnly := listing != nil && listing.Phone == (Phone{})
	if listing != nil {
		l := *listing
		l.Source = report.Source
		if linkOnly {
			err = insertLinkOnly(ctx, tx, id, l, t.clock.Now())
		} else {
			err = insertListing(ctx, tx, l, t.clock.Now())
		}
		if err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	switch {
	case linkOnly:
		report.LinkOnly++
	case listing != nil:
		report.Listings++
	}
	if listing != nil {
		t.publish(listing.Phone)
	}
	return nil
}

func insertLinkOnly(ctx context.Context, db execer, externalID string, l Listing, now time.Time) error {
	if l.URL == "" {
		return fmt.Errorf("link-only listing %s from %s has no post link", externalID, l.Source)
	}
	var priceMin, priceMax sql.NullInt64
	if l.Price != nil {
		priceMin = sql.NullInt64{Int64: l.Price.Min, Valid: true}
		priceMax = sql.NullInt64{Int64: l.Price.Max, Valid: l.Price.Max != 0}
	}
	_, err := db.ExecContext(ctx,
		`INSERT INTO link_listing (source, external_id, house_type, price_min, price_max, area, note, url, discovered_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.Source, externalID, l.HouseType.name, priceMin, priceMax, l.Area, l.Note, l.URL, now.UnixMilli())
	if err != nil {
		return fmt.Errorf("add link-only listing %s: %w", externalID, err)
	}
	return nil
}
