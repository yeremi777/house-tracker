package social

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"house-tracker/internal/tracker"
)

// Group is one public Facebook group and the house type its posts are about.
type Group struct {
	URL       string
	HouseType tracker.HouseType
}

// Facebook reads the newest posts of public groups through the apify/facebook-groups-scraper actor.
type Facebook struct {
	actor         actor
	groups        []Group
	postsPerGroup int
}

func NewFacebook(baseURL, token string, groups []Group, postsPerGroup int) (*Facebook, error) {
	switch {
	case len(groups) == 0:
		return nil, errors.New("at least one facebook group is required")
	case postsPerGroup < 1:
		return nil, errors.New("posts per facebook group must be at least 1")
	}
	for _, g := range groups {
		if strings.TrimSpace(g.URL) == "" || g.HouseType == (tracker.HouseType{}) {
			return nil, fmt.Errorf("facebook group %+v needs a url and a house type", g)
		}
	}
	a, err := newActor(baseURL, token, "apify~facebook-groups-scraper")
	if err != nil {
		return nil, err
	}
	return &Facebook{actor: a, groups: groups, postsPerGroup: postsPerGroup}, nil
}

func (f *Facebook) Name() string { return "fb" }

type groupPost struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Time  string `json:"time"`
	Text  string `json:"text"`
	Error string `json:"error"`
}

// Page runs the actor for one group, the group at index cursor, and returns its newest posts first.
func (f *Facebook) Page(ctx context.Context, cursor string) ([]tracker.SourceItem, string, error) {
	index := 0
	if cursor != "" {
		var err error
		if index, err = strconv.Atoi(cursor); err != nil || index < 0 || index >= len(f.groups) {
			return nil, "", fmt.Errorf("facebook cursor %q is not one this source made", cursor)
		}
	}
	group := f.groups[index]
	posts, err := f.run(ctx, group)
	if err != nil {
		return nil, "", err
	}
	slices.SortStableFunc(posts, func(a, b groupPost) int { return postedAt(b).Compare(postedAt(a)) })
	var items []tracker.SourceItem
	for _, p := range posts {
		if p.Error != "" || p.ID == "" {
			log.Printf("fb group %s: skipped an item: %s", group.URL, cmp.Or(p.Error, "no post id"))
			continue
		}
		items = append(items, tracker.SourceItem{ID: p.ID, Post: &tracker.Post{Text: p.Text, URL: p.URL, HouseType: group.HouseType}})
	}
	next := ""
	if index+1 < len(f.groups) {
		next = strconv.Itoa(index + 1)
	}
	return items, next, nil
}

// postedAt reads the post time; an unreadable time sorts last instead of failing the page.
func postedAt(p groupPost) time.Time {
	t, _ := time.Parse(time.RFC3339, p.Time)
	return t
}

func (f *Facebook) run(ctx context.Context, group Group) ([]groupPost, error) {
	posts, err := runActor[groupPost](ctx, f.actor, map[string]any{
		"startUrls":    []map[string]string{{"url": group.URL}},
		"resultsLimit": f.postsPerGroup,
		"viewOption":   "CHRONOLOGICAL",
	})
	if err != nil {
		return nil, fmt.Errorf("fb group %s: %w", group.URL, err)
	}
	return posts, nil
}
