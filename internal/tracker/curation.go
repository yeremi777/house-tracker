package tracker

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// SourceItem is one post or place: a Listing when the Source reads it, a Post when Curate must.
type SourceItem struct {
	ID      string
	Listing *Listing
	Post    *Post
}

// Post is a free-text social media post; a zero PostedAt means the Source gave no readable date.
type Post struct {
	Text     string
	URL      string
	PostedAt time.Time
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

// Classification is what a Classifier read from one post; a zero field means the post did not say.
type Classification struct {
	Kind       Kind
	HouseType  HouseType
	Price      int64
	Area       string
	OwnerPhone Phone
}

// Classifier reads posts in one batch and returns one Classification per post, in order.
type Classifier interface {
	Classify(ctx context.Context, posts []PostToClassify) ([]Classification, error)
}

// Source pages through its items, newest first where it has an order.
type Source interface {
	Name() string
	// Page returns the items at cursor, newer than since where the Source can filter, and the next cursor; "" is the first page and the end.
	Page(ctx context.Context, cursor string, since time.Time) (items []SourceItem, next string, err error)
}

// CurationReport counts what one Curation of one Source did.
type CurationReport struct {
	Source        string
	Fetched       int
	New           int
	Listings      int
	LinkOnly      int
	Duplicates    int
	Old           int
	Unclassified  int
	ClassifyError error
}

// classifyBatch stays small because free models can take over a minute for a handful of posts.
const classifyBatch = 5

type pendingPost struct {
	id          string
	post        Post
	phones      []Phone
	fingerprint string
	copies      []string
}

// fetchOverlap asks again for the hour before a page's last fetch, because Facebook can show a post later than the time it carries.
const fetchOverlap = time.Hour

// pageFetch is when a page was fetched, kept as the page's last fetch once all its items were taken.
type pageFetch struct {
	cursor string
	at     time.Time
}

// Curate reads up to limit unseen items no older than maxAge from src, fetching at most five times limit
// and asking each page only for items since its last fetch.
func (t *Tracker) Curate(ctx context.Context, src Source, limit int, maxAge time.Duration, classifier Classifier) (CurationReport, error) {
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
	oldest := t.clock.Now().Add(-maxAge)
	var whole []pageFetch
	cursor := ""
	for report.New < limit && report.Fetched < ceiling {
		since, err := t.lastFetch(ctx, report.Source, cursor)
		if err != nil {
			return report, errors.Join(err, flush())
		}
		since = since.Add(-fetchOverlap)
		if since.Before(oldest) {
			since = oldest
		}
		fetchedAt := t.clock.Now()
		items, next, err := src.Page(ctx, cursor, since)
		if err != nil {
			return report, errors.Join(fmt.Errorf("curate %s: %w", report.Source, err), flush())
		}
		cut := false
		for _, item := range items {
			if report.New == limit || report.Fetched == ceiling {
				cut = true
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
			if seen || slices.ContainsFunc(batch, func(p pendingPost) bool { return p.id == item.ID || slices.Contains(p.copies, item.ID) }) {
				continue
			}
			if item.Post != nil && !item.Post.PostedAt.IsZero() && item.Post.PostedAt.Before(oldest) {
				report.Old++
				continue
			}
			if item.Post != nil && strings.TrimSpace(item.Post.Text) != "" {
				p := pendingPost{id: item.ID, post: *item.Post, phones: phonesIn(item.Post.Text), fingerprint: fingerprint(item.Post.Text)}
				copied, err := t.recordCopy(ctx, &report, batch, p)
				if err != nil {
					return report, errors.Join(err, flush())
				}
				if copied {
					continue
				}
				report.New++
				batch = append(batch, p)
				if len(batch) == classifyBatch {
					if err := flush(); err != nil {
						return report, err
					}
				}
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
			if err := t.recordItem(ctx, &report, item.ID, "no_phone", nil); err != nil {
				return report, errors.Join(err, flush())
			}
		}
		if !cut {
			whole = append(whole, pageFetch{cursor: cursor, at: fetchedAt})
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if err := flush(); err != nil {
		return report, err
	}
	return report, t.recordFetches(ctx, report.Source, whole)
}

// lastFetch is when the page at cursor was last fetched whole, or the zero time.
func (t *Tracker) lastFetch(ctx context.Context, source, cursor string) (time.Time, error) {
	var ms int64
	err := t.db.QueryRowContext(ctx, `SELECT fetched_at FROM source_fetch WHERE source = ? AND cursor = ?`, source, cursor).Scan(&ms)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("look up the last fetch of %s page %q: %w", source, cursor, err)
	}
	return time.UnixMilli(ms), nil
}

func (t *Tracker) recordFetches(ctx context.Context, source string, fetches []pageFetch) error {
	for _, f := range fetches {
		if _, err := t.db.ExecContext(ctx,
			`INSERT INTO source_fetch (source, cursor, fetched_at) VALUES (?, ?, ?) ON CONFLICT (source, cursor) DO UPDATE SET fetched_at = excluded.fetched_at`,
			source, f.cursor, f.at.UnixMilli()); err != nil {
			return fmt.Errorf("record the fetch of %s page %q: %w", source, f.cursor, err)
		}
	}
	return nil
}

// classifyAndRecord classifies a batch; a missing or failing classifier leaves it unclassified.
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
		for _, copy := range p.copies {
			if err := t.recordItem(ctx, report, copy, outcome, nil); err != nil {
				return err
			}
		}
		if err := t.rememberText(ctx, p.fingerprint, outcome); err != nil {
			return err
		}
	}
	return nil
}

// recordCopy records p as seen without reading it when its text matches a post already read or waiting in batch.
func (t *Tracker) recordCopy(ctx context.Context, report *CurationReport, batch []pendingPost, p pendingPost) (bool, error) {
	if p.fingerprint == "" {
		return false, nil
	}
	if i := slices.IndexFunc(batch, func(b pendingPost) bool { return b.fingerprint == p.fingerprint }); i >= 0 {
		batch[i].copies = append(batch[i].copies, p.id)
		report.Duplicates++
		return true, nil
	}
	var outcome string
	err := t.db.QueryRowContext(ctx, `SELECT outcome FROM post_text WHERE fingerprint = ?`, p.fingerprint).Scan(&outcome)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look up post text: %w", err)
	}
	report.Duplicates++
	return true, t.recordItem(ctx, report, p.id, outcome, nil)
}

// rememberText stores the outcome of a post's text so later copies skip the classifier.
func (t *Tracker) rememberText(ctx context.Context, fingerprint, outcome string) error {
	if fingerprint == "" {
		return nil
	}
	_, err := t.db.ExecContext(ctx,
		`INSERT INTO post_text (fingerprint, outcome, first_seen_at) VALUES (?, ?, ?) ON CONFLICT (fingerprint) DO UPDATE SET outcome = excluded.outcome`,
		fingerprint, outcome, t.clock.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("remember post text: %w", err)
	}
	return nil
}

var linkInText = regexp.MustCompile(`(?:https?://|www\.|wa\.me/)\S+`)

// fingerprint identifies a post's text regardless of case, spacing, punctuation, emoji, and links; "" when nothing is left.
func fingerprint(text string) string {
	words := strings.FieldsFunc(linkInText.ReplaceAllString(strings.ToLower(text), " "), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) == 0 {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.Join(words, " ")))
	return hex.EncodeToString(sum[:16])
}

// reading turns a post and its Classification into an outcome and a Listing; an unclear house type reads as kost.
func reading(p pendingPost, c *Classification) (string, *Listing) {
	listing := &Listing{HouseType: Kost, URL: p.post.URL, Note: p.post.Text}
	if len(p.phones) > 0 {
		listing.Phone = p.phones[0]
	}
	if c == nil || (c.Kind != KindOffer && c.Kind != KindSeeker && c.Kind != KindOther) {
		listing.Note = unclassifiedMark + p.post.Text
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
	if c.Price > 0 {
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

// phonesIn finds the distinct Indonesian mobile numbers in text, trimming digit groups that run on.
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

// recordItem stores an item's outcome together with its Listing.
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
	repeat := false
	if listing != nil && !linkOnly {
		err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM listing WHERE phone = ? AND house_type = ? AND price IS ? AND done_at IS NULL)`,
			listing.Phone.e164, listing.HouseType.name, sql.NullInt64{Int64: listing.Price, Valid: listing.Price > 0}).Scan(&repeat)
		if err != nil {
			return fmt.Errorf("look up the same offer: %w", err)
		}
	}
	if listing != nil && !repeat {
		l := *listing
		l.Source = report.Source
		if err := insertListing(ctx, tx, l, id, t.clock.Now()); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	switch {
	case repeat:
		report.Duplicates++
	case linkOnly:
		report.LinkOnly++
	case listing != nil:
		report.Listings++
	}
	if listing != nil && !repeat {
		t.publish(listing.Phone)
	}
	return nil
}

// unclassifiedMark starts the note of a Listing the classifier has not read.
const unclassifiedMark = "[unclassified] "

// ReReadReport counts what one ReadUnclassified did.
type ReReadReport struct {
	Read    int
	Kept    int
	Dropped int
}

type unreadListing struct {
	id         int64
	source     string
	externalID sql.NullString
	post       pendingPost
}

// ReadUnclassified sends open unclassified Listings to classifier again; a failed batch waits for the next run.
func (t *Tracker) ReadUnclassified(ctx context.Context, classifier Classifier) (ReReadReport, error) {
	var report ReReadReport
	if classifier == nil {
		return report, nil
	}
	unread, err := t.unclassified(ctx)
	if err != nil {
		return report, err
	}
	for start := 0; start < len(unread); start += classifyBatch {
		batch := unread[start:min(start+classifyBatch, len(unread))]
		inputs := make([]PostToClassify, len(batch))
		for i, u := range batch {
			inputs[i] = PostToClassify{Text: u.post.post.Text, Phones: u.post.phones}
		}
		results, err := classifier.Classify(ctx, inputs)
		if err == nil && len(results) != len(batch) {
			err = fmt.Errorf("classifier returned %d results for %d posts", len(results), len(batch))
		}
		if err != nil {
			return report, err
		}
		for i, u := range batch {
			outcome, listing := reading(u.post, &results[i])
			if err := t.applyReading(ctx, u, outcome, listing); err != nil {
				return report, err
			}
			report.Read++
			if listing == nil {
				report.Dropped++
			} else {
				report.Kept++
			}
		}
	}
	return report, nil
}

func (t *Tracker) unclassified(ctx context.Context) ([]unreadListing, error) {
	rows, err := t.db.QueryContext(ctx,
		`SELECT id, source, external_id, url, note FROM listing
		WHERE done_at IS NULL AND note LIKE ? AND (phone IS NULL OR phone NOT IN (SELECT phone FROM skipped_number))
		ORDER BY id`,
		unclassifiedMark+"%")
	if err != nil {
		return nil, fmt.Errorf("read unclassified listings: %w", err)
	}
	defer rows.Close()
	var unread []unreadListing
	for rows.Next() {
		var (
			u    unreadListing
			note string
		)
		if err := rows.Scan(&u.id, &u.source, &u.externalID, &u.post.post.URL, &note); err != nil {
			return nil, err
		}
		u.post.post.Text = strings.TrimPrefix(note, unclassifiedMark)
		u.post.phones = phonesIn(u.post.post.Text)
		unread = append(unread, u)
	}
	return unread, rows.Err()
}

// applyReading updates an unclassified Listing for an offer and removes it otherwise.
func (t *Tracker) applyReading(ctx context.Context, u unreadListing, outcome string, listing *Listing) error {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if listing == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM listing WHERE id = ?`, u.id)
	} else {
		_, err = tx.ExecContext(ctx,
			`UPDATE listing SET phone = ?, house_type = ?, price = ?, area = ?, note = ? WHERE id = ?`,
			sql.NullString{String: listing.Phone.e164, Valid: listing.Phone != (Phone{})},
			listing.HouseType.name,
			sql.NullInt64{Int64: listing.Price, Valid: listing.Price > 0},
			listing.Area, listing.Note, u.id)
	}
	if err != nil {
		return fmt.Errorf("apply the reading of listing %d: %w", u.id, err)
	}
	if u.externalID.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE source_item SET outcome = ? WHERE source = ? AND external_id = ?`,
			outcome, u.source, u.externalID.String); err != nil {
			return fmt.Errorf("record the reading of %s item %s: %w", u.source, u.externalID.String, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if listing != nil {
		t.publish(listing.Phone)
	} else {
		t.publish(Phone{})
	}
	return nil
}
