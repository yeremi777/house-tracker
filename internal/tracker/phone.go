package tracker

import "errors"

// Phone is an Indonesian mobile number in E.164 form.
type Phone struct {
	e164 string
}

var ErrInvalidPhone = errors.New("not an Indonesian mobile number")

func ParsePhone(raw string) (Phone, error) {
	return Phone{}, errors.New("not implemented")
}

func (p Phone) String() string {
	return p.e164
}
