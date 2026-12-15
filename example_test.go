package gomath_test

import (
	"context"
	"errors"
	"fmt"

	gomath "github.com/faustbrian/go-math"
	"github.com/faustbrian/go-math/decimal"
	"github.com/faustbrian/go-math/integer"
)

func Example_integer() {
	value, _ := integer.Parse("ff", integer.ParseOptions{
		Base: 16, Limits: gomath.DefaultLimits(),
	})
	result, _ := value.Mul(context.Background(), integer.New(2), gomath.DefaultLimits())
	fmt.Println(result)
	// Output: 510
}

func Example_decimal() {
	price := decimal.MustParse("19.995")
	result, _ := price.Quantize(
		context.Background(), 2, gomath.RoundHalfEven, gomath.DefaultLimits(),
	)
	fmt.Println(result.Value, result.Conditions)
	// Output: 20.00 rounded,inexact
}

func Example_decimalSQL() {
	// A driver returns PostgreSQL numeric(20,6) columns as text.
	var price decimal.Decimal
	if err := price.Scan([]byte("19.990000")); err != nil {
		fmt.Println(err)
		return
	}
	limits := gomath.DefaultLimits()
	limits.MaxInputDigits = 20
	err := (&decimal.SQLScanner{Target: &price, Limits: limits}).Scan("123456789012345.000000")
	value, _ := price.Value()
	fmt.Println(value, errors.Is(err, decimal.ErrLimit))
	// Output: 19.990000 true
}
