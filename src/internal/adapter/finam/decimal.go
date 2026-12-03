package finam

import (
	"errors"
	"regexp"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/genproto/googleapis/type/decimal"
)

var decimalSyntax = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

func number(v *decimal.Decimal) (*domain.Decimal, error) {
	if v == nil {
		return nil, nil
	}
	if !decimalSyntax.MatchString(v.Value) {
		return nil, errors.New("invalid decimal")
	}
	n := domain.Decimal(v.Value)
	return &n, nil
}
