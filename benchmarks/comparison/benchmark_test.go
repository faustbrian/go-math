// Package comparison benchmarks go-math against APD and Shopspring and checks
// decimal results against both. It is a separate, non-releasable module so
// consumers of go-math do not inherit these comparison dependencies.
package comparison_test

import (
	"context"
	"testing"

	"github.com/cockroachdb/apd/v3"
	"github.com/faustbrian/go-math/decimal"
	shopspring "github.com/shopspring/decimal"
)

// BenchmarkDecimalAdd measures context-rounded addition of two pre-parsed
// 13-digit coefficients at precision 18, the go-math side of the comparison.
// Input/context setup is outside b.Loop; APD uses matching inputs/context,
// while Shopspring has different precision policy.
func BenchmarkDecimalAdd(b *testing.B) {
	left := decimal.MustParse("123456789.1234")
	right := decimal.MustParse("987654321.9876")
	operation := decimal.Context{
		Precision: 18, MinExponent: -100, MaxExponent: 100,
		Rounding: decimal.HalfEven,
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := operation.Add(context.Background(), left, right); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkAPDAdd measures APD addition into a fresh result at precision 18
// with the same pre-parsed operands as BenchmarkDecimalAdd. Setup is outside
// b.Loop; error/trap and defensive-resource policies differ between the
// libraries.
func BenchmarkAPDAdd(b *testing.B) {
	left, _, _ := apd.NewFromString("123456789.1234")
	right, _, _ := apd.NewFromString("987654321.9876")
	operation := apd.Context{
		Precision: 18, MinExponent: -100, MaxExponent: 100,
		Rounding: apd.RoundHalfEven,
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := operation.Add(new(apd.Decimal), left, right); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkShopspringAdd measures Shopspring addition of the same pre-parsed
// decimal values as BenchmarkDecimalAdd. Setup is outside b.Loop; this
// exact-add boundary does not apply the other benchmarks' significant-digit
// context.
func BenchmarkShopspringAdd(b *testing.B) {
	left := shopspring.RequireFromString("123456789.1234")
	right := shopspring.RequireFromString("987654321.9876")
	b.ReportAllocs()
	for b.Loop() {
		_ = left.Add(right)
	}
}
