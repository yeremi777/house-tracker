package tracker

import (
	"context"
	"errors"
)

// SourceItem is one post or place from a Source; Listing is nil when the item has no WhatsApp number.
type SourceItem struct {
	ID      string
	Listing *Listing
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

// Curate takes up to limit unseen Source items from src, fetching at most five times limit.
func (t *Tracker) Curate(ctx context.Context, src Source, limit int) (CurationReport, error) {
	return CurationReport{}, errors.New("not implemented")
}
