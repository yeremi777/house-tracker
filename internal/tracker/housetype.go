package tracker

import (
	"fmt"
	"strings"
)

// HouseType is the kind of rental an Opener asks about.
type HouseType struct {
	name string
}

var (
	Kost      = HouseType{name: "kost"}
	Kontrakan = HouseType{name: "kontrakan"}
)

func ParseHouseType(raw string) (HouseType, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case Kost.name:
		return Kost, nil
	case Kontrakan.name:
		return Kontrakan, nil
	}
	return HouseType{}, fmt.Errorf("house type %q is neither kost nor kontrakan", raw)
}

func (h HouseType) String() string {
	return h.name
}
