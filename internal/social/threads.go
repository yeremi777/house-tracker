package social

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"

	"house-tracker/internal/tracker"
)

// Keyword is one Threads search and the house type its posts are about.
type Keyword struct {
	Text      string
	HouseType tracker.HouseType
}

// Threads reads recent posts matching keywords through the watcher.data/search-threads-by-keywords actor.
type Threads struct {
	actor           actor
	keywords        []Keyword
	postsPerKeyword int
}

func NewThreads(baseURL, token string, keywords []Keyword, postsPerKeyword int) (*Threads, error) {
	switch {
	case len(keywords) == 0:
		return nil, errors.New("at least one threads keyword is required")
	case postsPerKeyword < 1:
		return nil, errors.New("posts per threads keyword must be at least 1")
	}
	for _, k := range keywords {
		if strings.TrimSpace(k.Text) == "" || k.HouseType == (tracker.HouseType{}) {
			return nil, fmt.Errorf("threads keyword %+v needs text and a house type", k)
		}
	}
	a, err := newActor(baseURL, token, "watcher.data~search-threads-by-keywords")
	if err != nil {
		return nil, err
	}
	return &Threads{actor: a, keywords: keywords, postsPerKeyword: postsPerKeyword}, nil
}

func (t *Threads) Name() string { return "threads" }

type threadsPost struct {
	ID        string   `json:"id"`
	URL       string   `json:"url"`
	CreatedAt unixTime `json:"created_at"`
	Text      string   `json:"text"`
}

// unixTime reads seconds since the epoch written as a JSON string or number; anything else reads as zero and sorts last.
type unixTime int64

func (u *unixTime) UnmarshalJSON(b []byte) error {
	seconds, err := strconv.ParseInt(strings.Trim(string(b), `"`), 10, 64)
	if err == nil {
		*u = unixTime(seconds)
	}
	return nil
}

// Page searches the keyword at index cursor and returns its posts newest first.
// The actor may return more posts than asked for and bills each one.
func (t *Threads) Page(ctx context.Context, cursor string) ([]tracker.SourceItem, string, error) {
	index := 0
	if cursor != "" {
		var err error
		if index, err = strconv.Atoi(cursor); err != nil || index < 0 || index >= len(t.keywords) {
			return nil, "", fmt.Errorf("threads cursor %q is not one this source made", cursor)
		}
	}
	keyword := t.keywords[index]
	posts, err := runActor[threadsPost](ctx, t.actor, map[string]any{
		"keywords":           []string{keyword.Text},
		"maxItemsPerKeyword": t.postsPerKeyword,
		"sortByRecent":       true,
	})
	if err != nil {
		return nil, "", fmt.Errorf("threads search %q: %w", keyword.Text, err)
	}
	slices.SortStableFunc(posts, func(a, b threadsPost) int { return int(b.CreatedAt - a.CreatedAt) })
	var items []tracker.SourceItem
	for _, p := range posts {
		if p.ID == "" {
			log.Printf("threads search %q: skipped an item without a post id", keyword.Text)
			continue
		}
		items = append(items, tracker.SourceItem{ID: p.ID, Post: &tracker.Post{Text: p.Text, URL: p.URL, HouseType: keyword.HouseType}})
	}
	next := ""
	if index+1 < len(t.keywords) {
		next = strconv.Itoa(index + 1)
	}
	return items, next, nil
}
