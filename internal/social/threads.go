package social

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

// Threads reads recent posts matching keywords through the watcher.data/search-threads-by-keywords actor.
type Threads struct {
	actor           actor
	keywords        []string
	postsPerKeyword int
}

// NewThreads searches Threads for each keyword.
func NewThreads(baseURL, token string, keywords []string, postsPerKeyword int) (*Threads, error) {
	switch {
	case len(keywords) == 0:
		return nil, errors.New("at least one threads keyword is required")
	case postsPerKeyword < 1:
		return nil, errors.New("posts per threads keyword must be at least 1")
	}
	if slices.ContainsFunc(keywords, func(k string) bool { return strings.TrimSpace(k) == "" }) {
		return nil, errors.New("threads keywords must not be empty")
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

// unixTime reads epoch seconds from a JSON string or number; anything else reads as zero.
type unixTime int64

// time is the post time, or the zero time when the actor gave none.
func (u unixTime) time() time.Time {
	if u == 0 {
		return time.Time{}
	}
	return time.Unix(int64(u), 0)
}

func (u *unixTime) UnmarshalJSON(b []byte) error {
	seconds, err := strconv.ParseInt(strings.Trim(string(b), `"`), 10, 64)
	if err == nil {
		*u = unixTime(seconds)
	}
	return nil
}

// Page searches the keyword at cursor, newest first; the actor bills every post it returns.
func (t *Threads) Page(ctx context.Context, cursor string, _ time.Time) ([]tracker.SourceItem, string, error) {
	index := 0
	if cursor != "" {
		var err error
		if index, err = strconv.Atoi(cursor); err != nil || index < 0 || index >= len(t.keywords) {
			return nil, "", fmt.Errorf("threads cursor %q is not one this source made", cursor)
		}
	}
	keyword := t.keywords[index]
	posts, err := runActor[threadsPost](ctx, t.actor, map[string]any{
		"keywords":           []string{keyword},
		"maxItemsPerKeyword": t.postsPerKeyword,
		"sortByRecent":       true,
	})
	if err != nil {
		return nil, "", fmt.Errorf("threads search %q: %w", keyword, err)
	}
	slices.SortStableFunc(posts, func(a, b threadsPost) int { return int(b.CreatedAt - a.CreatedAt) })
	var items []tracker.SourceItem
	for _, p := range posts {
		if p.ID == "" {
			log.Printf("threads search %q: skipped an item without a post id", keyword)
			continue
		}
		items = append(items, tracker.SourceItem{ID: p.ID, Post: &tracker.Post{Text: p.Text, URL: p.URL, PostedAt: p.CreatedAt.time()}})
	}
	next := ""
	if index+1 < len(t.keywords) {
		next = strconv.Itoa(index + 1)
	}
	return items, next, nil
}
