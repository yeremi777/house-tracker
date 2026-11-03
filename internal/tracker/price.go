package tracker

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ParsePrice reads rupiah amounts such as "1.300.000" or "1,3jt"; empty means unknown.
func ParsePrice(raw string) (int64, error) {
	s := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), " ", ""))
	if s == "" {
		return 0, nil
	}
	s = strings.TrimPrefix(s, "rp")
	var rupiah int64
	if number, ok := strings.CutSuffix(s, "juta"); ok || strings.HasSuffix(s, "jt") {
		if !ok {
			number = strings.TrimSuffix(s, "jt")
		}
		millions, err := strconv.ParseFloat(strings.ReplaceAll(number, ",", "."), 64)
		if err != nil {
			return 0, fmt.Errorf("price %q is not a rupiah amount", raw)
		}
		rupiah = int64(math.Round(millions * 1_000_000))
	} else {
		n, err := strconv.ParseInt(strings.NewReplacer(".", "", ",", "").Replace(s), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("price %q is not a rupiah amount", raw)
		}
		rupiah = n
	}
	if rupiah <= 0 {
		return 0, fmt.Errorf("price %q must be above zero", raw)
	}
	return rupiah, nil
}
