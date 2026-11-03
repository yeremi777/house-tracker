package tracker

import (
	"context"
	"errors"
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
type Curator struct{}

// NewCurator runs Curations under ctx, which outlives each request that starts one.
func NewCurator(ctx context.Context, tr *Tracker, sources []CuratorSource, limits map[string]int, maxAge time.Duration, classifier Classifier, notifier Notifier) (*Curator, error) {
	return nil, errors.New("not implemented")
}

// Sources lists every Source with its Source switch.
func (c *Curator) Sources(ctx context.Context) ([]SourceState, error) {
	return nil, errors.New("not implemented")
}

// Switch turns a Source's switch on or off for the next Curation.
func (c *Curator) Switch(ctx context.Context, name string, on bool) error {
	return errors.New("not implemented")
}

// Start begins a Curation of the switched-on Sources in the background and names them; Telegram hears when it ends.
func (c *Curator) Start() ([]string, error) {
	return nil, errors.New("not implemented")
}

// Last is the running or latest Curation since the tracker started; false when there was none.
func (c *Curator) Last() (CurationRun, bool) {
	return CurationRun{}, false
}
