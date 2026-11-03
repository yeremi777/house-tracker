package tracker_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

// curatorFor builds a Curator over facebook and threads fakes, with maps lacking its key.
func (h *harness) curatorFor(t *testing.T, fb, th tracker.Source, c tracker.Classifier) *tracker.Curator {
	t.Helper()
	return h.curatorWith(t, fb, th, c, h.notifier)
}

func (h *harness) curatorWith(t *testing.T, fb, th tracker.Source, c tracker.Classifier, n tracker.Notifier) *tracker.Curator {
	t.Helper()
	cur, err := tracker.NewCurator(context.Background(), h.tracker, []tracker.CuratorSource{
		{Name: "facebook", Source: fb},
		{Name: "threads", Source: th},
		{Name: "maps", Unavailable: "GOOGLE_PLACES_API_KEY is not set"},
	}, map[string]int{"facebook": 10, "threads": 10, "maps": 20}, maxAge, c, n)
	if err != nil {
		t.Fatal(err)
	}
	return cur
}

func switches(t *testing.T, cur *tracker.Curator) map[string]tracker.SourceState {
	t.Helper()
	states, err := cur.Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]tracker.SourceState{}
	for _, s := range states {
		byName[s.Name] = s
	}
	return byName
}

func TestSourceSwitchesStartOffAndKeepTheirStateAcrossRestarts(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	fb, th := &fakeSource{name: "facebook", pageSize: 5}, &fakeSource{name: "threads", pageSize: 5}
	cur := h.curatorFor(t, fb, th, nil)
	if fb.pages+th.pages != 0 {
		t.Errorf("building the curator fetched %d pages, want none", fb.pages+th.pages)
	}

	for name, s := range switches(t, cur) {
		if s.On {
			t.Errorf("%s starts on, want off", name)
		}
	}
	if err := cur.Switch(context.Background(), "facebook", true); err != nil {
		t.Fatal(err)
	}

	restarted := switches(t, h.curatorFor(t, fb, th, nil))
	if !restarted["facebook"].On || restarted["threads"].On || restarted["maps"].On {
		t.Errorf("after a restart = %+v, want only facebook on", restarted)
	}
}

func TestAnUnavailableOrUnknownSourceRefusesToSwitchOn(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	cur := h.curatorFor(t, &fakeSource{name: "facebook"}, &fakeSource{name: "threads"}, nil)

	if got := switches(t, cur)["maps"].Unavailable; got != "GOOGLE_PLACES_API_KEY is not set" {
		t.Errorf("maps unavailable = %q, want the missing key", got)
	}
	if err := cur.Switch(context.Background(), "maps", true); err == nil || !strings.Contains(err.Error(), "GOOGLE_PLACES_API_KEY") {
		t.Errorf("switching maps on = %v, want a refusal naming the key", err)
	}
	if err := cur.Switch(context.Background(), "mamikos", true); !errors.Is(err, tracker.ErrUnknownSource) {
		t.Errorf("switching mamikos on = %v, want ErrUnknownSource", err)
	}
	if switches(t, cur)["maps"].On {
		t.Error("maps is on after a refused switch")
	}
}

func TestNewCuratorRefusesASourceWithoutALimit(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	_, err := tracker.NewCurator(context.Background(), h.tracker, []tracker.CuratorSource{{Name: "facebook", Source: &fakeSource{name: "facebook"}}},
		map[string]int{}, maxAge, nil, h.notifier)
	if err == nil {
		t.Error("NewCurator without a facebook limit succeeded, want error")
	}
	_, err = tracker.NewCurator(context.Background(), h.tracker, []tracker.CuratorSource{{Name: "facebook", Source: &fakeSource{name: "threads"}}},
		map[string]int{"facebook": 10}, maxAge, nil, h.notifier)
	if err == nil {
		t.Error("NewCurator with a source named differently succeeded, want error")
	}
}

// told hands each notification to the test as it is sent.
type told chan string

func (c told) Notify(_ context.Context, text string) error {
	c <- text
	return nil
}

func (c told) next(t *testing.T) string {
	t.Helper()
	select {
	case text := <-c:
		return text
	case <-time.After(5 * time.Second):
		t.Fatal("no notification within 5s")
		return ""
	}
}

// heldSource holds each Page until the test releases it.
type heldSource struct {
	*fakeSource
	entered, release chan struct{}
}

func held(src *fakeSource) *heldSource {
	return &heldSource{fakeSource: src, entered: make(chan struct{}, 10), release: make(chan struct{})}
}

func (s *heldSource) Page(ctx context.Context, cursor string, since time.Time) ([]tracker.SourceItem, string, error) {
	s.entered <- struct{}{}
	<-s.release
	return s.fakeSource.Page(ctx, cursor, since)
}

func TestCurateNowRunsOnlyTheSwitchedOnSourcesAfterReadingUnclassifiedPosts(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	h.curateWith(t, []tracker.SourceItem{textItem("u", "kost wa 081111111111")}, &fakeClassifier{err: errors.New("rate limited")})
	fb := &fakeSource{name: "facebook", pageSize: 5, items: newest(t, 3, 1)}
	th := &fakeSource{name: "threads", pageSize: 5, items: newest(t, 13, 11)}
	c := &fakeClassifier{reply: offer}
	tell := make(told, 5)
	cur := h.curatorWith(t, fb, th, c, tell)
	if err := cur.Switch(context.Background(), "facebook", true); err != nil {
		t.Fatal(err)
	}

	started, err := cur.Start()
	if err != nil || len(started) != 1 || started[0] != "facebook" {
		t.Fatalf("Start = %v, %v; want facebook only", started, err)
	}
	done := tell.next(t)

	if th.pages != 0 || fb.pages == 0 {
		t.Errorf("pages fetched: facebook %d, threads %d; want facebook only", fb.pages, th.pages)
	}
	if len(c.batches) == 0 {
		t.Error("the unclassified post was not read again")
	}
	if !strings.HasPrefix(done, "Curation done") || !strings.Contains(done, "• facebook: 3 fetched, 3 new, 3 listings") || strings.Contains(done, "threads") {
		t.Errorf("summary = %q, want one facebook line", done)
	}
	if last, ok := cur.Last(); !ok || last.Running || len(last.Runs) != 1 || last.Runs[0].Source != "facebook" {
		t.Errorf("last = %+v, %v; want a finished run of facebook", last, ok)
	}
}

func TestCurateNowRefusesWhileOneRunsOrWhenEverySwitchIsOff(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	fb := held(&fakeSource{name: "facebook", pageSize: 5, items: newest(t, 3, 1)})
	th := &fakeSource{name: "threads", pageSize: 5, items: newest(t, 13, 11)}
	tell := make(told, 5)
	cur := h.curatorWith(t, fb, th, nil, tell)

	if _, err := cur.Start(); !errors.Is(err, tracker.ErrNoSourceOn) {
		t.Errorf("Start with every switch off = %v, want ErrNoSourceOn", err)
	}
	if err := cur.Switch(context.Background(), "facebook", true); err != nil {
		t.Fatal(err)
	}
	if _, err := cur.Start(); err != nil {
		t.Fatal(err)
	}
	<-fb.entered

	if _, err := cur.Start(); !errors.Is(err, tracker.ErrCurationRunning) || !strings.Contains(err.Error(), "09:00") {
		t.Errorf("a second Start = %v, want ErrCurationRunning with its start time", err)
	}
	if err := cur.Switch(context.Background(), "threads", true); err != nil {
		t.Fatal(err)
	}
	if last, ok := cur.Last(); !ok || !last.Running {
		t.Errorf("last while running = %+v, %v; want running", last, ok)
	}
	close(fb.release)
	tell.next(t)

	if th.pages != 0 {
		t.Errorf("threads, switched on during the run, was fetched %d times; want it left for the next run", th.pages)
	}
	if started, err := cur.Start(); err != nil || len(started) != 2 {
		t.Errorf("next Start = %v, %v; want facebook and threads", started, err)
	}
	tell.next(t)
}

func TestASourceThatFailsIsCountedAndNamedOnce(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	fb := &fakeSource{name: "facebook", pageSize: 5, items: newest(t, 2, 1)}
	th := &fakeSource{name: "threads", pageSize: 5, err: errors.New("apify 402: monthly usage hard limit exceeded")}
	tell := make(told, 2)
	cur := h.curatorWith(t, fb, th, nil, tell)
	for _, name := range []string{"facebook", "threads"} {
		if err := cur.Switch(context.Background(), name, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := cur.Start(); err != nil {
		t.Fatal(err)
	}
	done := tell.next(t)

	if !strings.Contains(done, "• threads: 0 fetched, 0 new, 0 listings, 0 link-only, 0 older than 72h; stopped early: apify 402: monthly usage hard limit exceeded") {
		t.Errorf("summary = %q, want the threads cause once", done)
	}
	if last, _ := cur.Last(); last.Troubled() != 1 {
		t.Errorf("troubled = %d, want 1", last.Troubled())
	}
}

func TestASourceSwitchedOnThatLostItsKeyIsLeftOut(t *testing.T) {
	h := newHarness(t, at(3, 9, 0), testPolicy())
	ctx := context.Background()
	limits := map[string]int{"maps": 20}
	keyed, err := tracker.NewCurator(ctx, h.tracker, []tracker.CuratorSource{{Name: "maps", Source: &fakeSource{name: "maps"}}}, limits, maxAge, nil, h.notifier)
	if err != nil {
		t.Fatal(err)
	}
	if err := keyed.Switch(ctx, "maps", true); err != nil {
		t.Fatal(err)
	}

	keyless, err := tracker.NewCurator(ctx, h.tracker, []tracker.CuratorSource{{Name: "maps", Unavailable: "GOOGLE_PLACES_API_KEY is not set"}}, limits, maxAge, nil, h.notifier)
	if err != nil {
		t.Fatal(err)
	}
	if switches(t, keyless)["maps"].On {
		t.Error("maps shows on without its key")
	}
	if _, err := keyless.Start(); !errors.Is(err, tracker.ErrNoSourceOn) {
		t.Errorf("Start = %v, want ErrNoSourceOn rather than curating a source without its key", err)
	}
}
