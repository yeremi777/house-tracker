package tracker

import (
	"context"
	"fmt"
)

// SourceItem is one post or place from a Source. A Source that reads its own Listings sets Listing;
// a Source of free-text posts sets Post and leaves the reading to Curate. Neither means no WhatsApp number.
type SourceItem struct {
	ID      string
	Listing *Listing
	Post    *Post
}

// Post is a free-text social media post; HouseType is what its group or search is about.
type Post struct {
	Text      string
	URL       string
	HouseType HouseType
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

// CurationReport counts what one Curation of one Source did.
type CurationReport struct {
	Source   string
	Fetched  int
	New      int
	Listings int
}

// Curate takes up to limit unseen Source items from src, fetching at most five times limit,
// and reads posts with phone numbers through classifier in batches of at most ten.
func (t *Tracker) Curate(ctx context.Context, src Source, limit int, classifier Classifier) (CurationReport, error) {
	report := CurationReport{Source: src.Name()}
	if limit < 1 {
		return report, fmt.Errorf("curation limit for %s must be at least 1", report.Source)
	}
	ceiling := 5 * limit
	cursor := ""
	for {
		items, next, err := src.Page(ctx, cursor)
		if err != nil {
			return report, fmt.Errorf("curate %s: %w", report.Source, err)
		}
		for _, item := range items {
			if report.New == limit || report.Fetched == ceiling {
				return report, nil
			}
			report.Fetched++
			isNew, err := t.recordSourceItem(ctx, report.Source, item)
			if err != nil {
				return report, err
			}
			if isNew {
				report.New++
				if item.Listing != nil {
					report.Listings++
				}
			}
		}
		if next == "" || report.New == limit || report.Fetched == ceiling {
			return report, nil
		}
		cursor = next
	}
}

// recordSourceItem stores an unseen item with its outcome and Listing together, and reports whether it was unseen.
func (t *Tracker) recordSourceItem(ctx context.Context, source string, item SourceItem) (bool, error) {
	if item.ID == "" {
		return false, fmt.Errorf("%s returned an item without an id", source)
	}
	outcome := "no_phone"
	if item.Listing != nil {
		outcome = "listing"
	}
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO source_item (source, external_id, outcome, seen_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		source, item.ID, outcome, t.clock.Now().UnixMilli())
	if err != nil {
		return false, fmt.Errorf("record %s item %s: %w", source, item.ID, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	if item.Listing != nil {
		l := *item.Listing
		l.Source = source
		if err := insertListing(ctx, tx, l, t.clock.Now()); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	if item.Listing != nil {
		t.publish(item.Listing.Phone)
	}
	return true, nil
}
