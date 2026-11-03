package apify

import (
	"context"
	"errors"

	"house-tracker/internal/tracker"
)

// Group is one public Facebook group and the house type its posts are about.
type Group struct {
	URL       string
	HouseType tracker.HouseType
}

// Facebook reads the newest posts of public groups through the apify/facebook-groups-scraper actor.
type Facebook struct{}

func NewFacebook(baseURL, token string, groups []Group, postsPerGroup int) (*Facebook, error) {
	return nil, errors.New("not implemented")
}

func (f *Facebook) Name() string { return "fb" }

func (f *Facebook) Page(ctx context.Context, cursor string) ([]tracker.SourceItem, string, error) {
	return nil, "", errors.New("not implemented")
}
