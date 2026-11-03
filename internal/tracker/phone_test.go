package tracker_test

import (
	"errors"
	"testing"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

func TestParsePhoneNormalizesIndonesianMobileNumbers(t *testing.T) {
	for _, raw := range []string{
		"081234567890",
		"0812 3456 7890",
		"0812-3456-7890",
		"0812.3456.7890",
		"6281234567890",
		"+62 812-3456-7890",
		"+62 (812) 3456 7890",
	} {
		p, err := tracker.ParsePhone(raw)
		if err != nil {
			t.Errorf("ParsePhone(%q) error: %v", raw, err)
			continue
		}
		if got := p.String(); got != "+6281234567890" {
			t.Errorf("ParsePhone(%q) = %q, want +6281234567890", raw, got)
		}
	}
}

func TestParsePhoneRejectsOtherInput(t *testing.T) {
	for _, raw := range []string{
		"",
		"0812",
		"02112345678",
		"+6512345678",
		"0812345678901234",
		"0812 3456 abcd",
		"halo 0812",
	} {
		if _, err := tracker.ParsePhone(raw); !errors.Is(err, tracker.ErrInvalidPhone) {
			t.Errorf("ParsePhone(%q) error = %v, want ErrInvalidPhone", raw, err)
		}
	}
}
