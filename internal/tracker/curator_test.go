package tracker_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

// curatorFor builds a Curator over facebook and threads fakes, with maps lacking its key.
func (h *harness) curatorFor(t *testing.T, fb, th *fakeSource, c tracker.Classifier) *tracker.Curator {
	t.Helper()
	cur, err := tracker.NewCurator(context.Background(), h.tracker, []tracker.CuratorSource{
		{Name: "facebook", Source: fb},
		{Name: "threads", Source: th},
		{Name: "maps", Unavailable: "GOOGLE_PLACES_API_KEY is not set"},
	}, map[string]int{"facebook": 10, "threads": 10, "maps": 20}, maxAge, c, h.notifier)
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
}
