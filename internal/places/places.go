package places

import (
	"context"
	"errors"

	"house-tracker/internal/tracker"
)

// Query is one Text Search, such as kost in Tebet.
type Query struct {
	HouseType tracker.HouseType
	Area      string
}

// Source reads kost and kontrakan with a WhatsApp-capable number from Google Maps.
type Source struct{}

func New(baseURL, apiKey string, queries []Query) (*Source, error) {
	return nil, errors.New("not implemented")
}

func (s *Source) Name() string { return "maps" }

func (s *Source) Page(ctx context.Context, cursor string) ([]tracker.SourceItem, string, error) {
	return nil, "", errors.New("not implemented")
}
