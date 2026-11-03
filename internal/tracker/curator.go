package tracker

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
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

// CurationRun is one Curation the operator started; Runs fill in as its Sources finish, and Summary is what Telegram heard when it ended.
type CurationRun struct {
	Started time.Time
	Sources []string
	Running bool
	Runs    []SourceRun
	Summary string
}

// Troubled counts the Sources that stopped early or left posts unclassified.
func (r CurationRun) Troubled() int {
	n := 0
	for _, s := range r.Runs {
		if s.Stopped != nil || s.ClassifyError != nil {
			n++
		}
	}
	return n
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
		case s.Source != nil && s.Source.Name() != s.Name:
			return nil, fmt.Errorf("curation source %s is named %s by its source", s.Name, s.Source.Name())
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
	states, err := c.Sources(c.ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last != nil && c.last.Running {
		return nil, fmt.Errorf("%w since %s", ErrCurationRunning, c.last.Started.In(wib).Format("15:04"))
	}
	var picked []CuratorSource
	for i, s := range states {
		if s.On {
			picked = append(picked, c.sources[i])
		}
	}
	if len(picked) == 0 {
		return nil, ErrNoSourceOn
	}
	run := &CurationRun{Started: c.tracker.clock.Now(), Running: true}
	for _, s := range picked {
		run.Sources = append(run.Sources, s.Name)
	}
	c.last = run
	go c.curate(run, picked)
	c.tracker.publish(Phone{})
	return slices.Clone(run.Sources), nil
}

// Last is the running or latest Curation since the tracker started; false when there was none.
func (c *Curator) Last() (CurationRun, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last == nil {
		return CurationRun{}, false
	}
	last := *c.last
	last.Sources = slices.Clone(last.Sources)
	last.Runs = slices.Clone(last.Runs)
	return last, true
}

// curate reads unclassified posts again, then each picked Source, and tells the operator what each did.
func (c *Curator) curate(run *CurationRun, picked []CuratorSource) {
	reread, rereadErr := c.tracker.ReadUnclassified(c.ctx, c.classifier)
	for _, s := range picked {
		report, err := c.tracker.Curate(c.ctx, s.Source, c.limits[s.Name], c.maxAge, c.classifier)
		c.mu.Lock()
		run.Runs = append(run.Runs, SourceRun{CurationReport: report, Stopped: err})
		c.mu.Unlock()
		c.tracker.publish(Phone{})
	}
	c.mu.Lock()
	run.Running = false
	summary := curationSummary(*run, reread, rereadErr, c.maxAge)
	run.Summary = summary
	c.mu.Unlock()
	c.tracker.publish(Phone{})
	log.Print(summary)
	if err := c.notifier.Notify(c.ctx, summary); err != nil {
		log.Printf("tell the operator the curation is done: %v", err)
	}
}

// curationSummary is one line per Source, with what stopped it or left its posts unclassified.
func curationSummary(run CurationRun, reread ReReadReport, rereadErr error, maxAge time.Duration) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Curation done (started %s)", run.Started.In(wib).Format("15:04"))
	if reread.Read > 0 {
		fmt.Fprintf(&b, "\n• unclassified posts read again: %d, %d kept", reread.Read, reread.Kept)
	}
	if rereadErr != nil {
		fmt.Fprintf(&b, "\n• unclassified posts wait for the next curation: %v", rereadErr)
	}
	for _, r := range run.Runs {
		fmt.Fprintf(&b, "\n• %s: %d fetched, %d new, %d listings, %d link-only, %d older than %s",
			r.Source, r.Fetched, r.New, r.Listings, r.LinkOnly, r.Old, hours(maxAge))
		if r.ClassifyError != nil {
			fmt.Fprintf(&b, "; classifier failed, %d posts wait unclassified", r.Unclassified)
		}
		if r.Stopped != nil {
			fmt.Fprintf(&b, "; stopped early: %v", r.Stopped)
		}
	}
	return b.String()
}

// hours writes a whole number of hours as "72h" and anything else as Go writes it.
func hours(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	return d.String()
}
