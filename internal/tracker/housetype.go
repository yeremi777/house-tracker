package tracker

import "errors"

// HouseType is the kind of rental an Opener asks about.
type HouseType struct {
	name string
}

var (
	Kost      = HouseType{name: "kost"}
	Kontrakan = HouseType{name: "kontrakan"}
)

func ParseHouseType(raw string) (HouseType, error) {
	return HouseType{}, errors.New("not implemented")
}

func (h HouseType) String() string {
	return h.name
}
