package tracker

import (
	"errors"
	"fmt"
	"strings"
)

// Phone is an Indonesian mobile number in E.164 form.
type Phone struct {
	e164 string
}

var ErrInvalidPhone = errors.New("not an Indonesian mobile number")

var phoneSeparators = strings.NewReplacer(" ", "", "-", "", ".", "", "(", "", ")", "")

// ParsePhone accepts 08…, 628…, or +628… numbers with spaces, dots, dashes, or brackets.
func ParsePhone(raw string) (Phone, error) {
	digits := phoneSeparators.Replace(raw)
	var subscriber string
	switch {
	case strings.HasPrefix(digits, "+62"):
		subscriber = digits[3:]
	case strings.HasPrefix(digits, "62"):
		subscriber = digits[2:]
	case strings.HasPrefix(digits, "0"):
		subscriber = digits[1:]
	default:
		return Phone{}, fmt.Errorf("%w: %q", ErrInvalidPhone, raw)
	}
	if !strings.HasPrefix(subscriber, "8") || len(subscriber) < 9 || len(subscriber) > 12 || strings.Trim(subscriber, "0123456789") != "" {
		return Phone{}, fmt.Errorf("%w: %q", ErrInvalidPhone, raw)
	}
	return Phone{e164: "+62" + subscriber}, nil
}

func (p Phone) String() string {
	return p.e164
}
