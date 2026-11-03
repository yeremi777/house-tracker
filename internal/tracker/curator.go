package tracker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

var (
	ErrCurationRunning = errors.New("a curation is already running")
	ErrNoSourceOn      = errors.New("every source is switched off")
	ErrUnknownSource   = errors.New("no such source")
)

// CuratorSource is a Source the operator can switch on, or the setting it lacks when Source is nil.
type CuratorSource struct {
	Name        string
	Source      Source
	Unavailable string
}

// SourceState is one Source with its Source switch; Unavailable names what it lacks to run, empty when it can run.
type SourceState struct {
	Name        string
	On          bool
	Unavailable string
}

// SourceRun is what one Source did in a Curation; Stopped is why it ended early, nil when it finished.
type SourceRun struct {
	CurationReport
	Stopped error
}

// CurationRun is one Curation the operator started; Runs fill in as its Sources finish.
type CurationRun struct {
	Started time.Time
	Sources []string
	Running bool
	Runs    []SourceRun
}

// Curator runs a Curation of the switched-on Sources when the operator asks, one at a time.
type Curator struct {
	ctx        context.Context
	tracker    *Tracker
	sources    []CuratorSource
	limits     map[string]int
	maxAge     time.Duration
	classifier Classifier
	notifier   Notifier

	mu   sync.Mutex
	last *CurationRun
}

// NewCurator runs Curations under ctx, which outlives each request that starts one.
func NewCurator(ctx context.Context, tr *Tracker, sources []CuratorSource, limits map[string]int, maxAge time.Duration, classifier Classifier, notifier Notifier) (*Curator, error) {
	if maxAge <= 0 {
		return nil, errors.New("curation max age must be positive")
	}
	if notifier == nil {
		return nil, errors.New("the curator needs a notifier")
	}
	for i, s := range sources {
		switch {
		case s.Name == "" || slices.ContainsFunc(sources[:i], func(o CuratorSource) bool { return o.Name == s.Name }):
			return nil, fmt.Errorf("curation source %q must have a unique name", s.Name)
		case s.Source == nil && s.Unavailable == "":
			return nil, fmt.Errorf("curation source %s needs a source or the reason it is unavailable", s.Name)
		case s.Source != nil && limits[s.Name] < 1:
			return nil, fmt.Errorf("curation source %s needs a limit of at least 1", s.Name)
		}
	}
	return &Curator{ctx: ctx, tracker: tr, sources: sources, limits: limits, maxAge: maxAge, classifier: classifier, notifier: notifier}, nil
}

// Sources lists every Source with its Source switch.
func (c *Curator) Sources(ctx context.Context) ([]SourceState, error) {
	rows, err := c.tracker.db.QueryContext(ctx, `SELECT source FROM source_switch WHERE switched_on`)
	if err != nil {
		return nil, fmt.Errorf("read source switches: %w", err)
	}
	defer rows.Close()
	var on []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		on = append(on, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	states := make([]SourceState, len(c.sources))
	for i, s := range c.sources {
		states[i] = SourceState{Name: s.Name, On: s.Source != nil && slices.Contains(on, s.Name), Unavailable: s.Unavailable}
	}
	return states, nil
}

// Switch turns a Source's switch on or off for the next Curation.
func (c *Curator) Switch(ctx context.Context, name string, on bool) error {
	i := slices.IndexFunc(c.sources, func(s CuratorSource) bool { return s.Name == name })
	if i < 0 {
		return fmt.Errorf("%w: %q", ErrUnknownSource, name)
	}
	if on && c.sources[i].Source == nil {
		return fmt.Errorf("%s cannot switch on: %s", name, c.sources[i].Unavailable)
	}
	if _, err := c.tracker.db.ExecContext(ctx,
		`INSERT INTO source_switch (source, switched_on) VALUES (?, ?) ON CONFLICT (source) DO UPDATE SET switched_on = excluded.switched_on`,
		name, on); err != nil {
		return fmt.Errorf("switch %s: %w", name, err)
	}
	c.tracker.publish(Phone{})
	return nil
}

// Start begins a Curation of the switched-on Sources in the background and names them; Telegram hears when it ends.
func (c *Curator) Start() ([]string, error) {
	return nil, errors.New("not implemented")
}

// Last is the running or latest Curation since the tracker started; false when there was none.
func (c *Curator) Last() (CurationRun, bool) {
	return CurationRun{}, false
}
