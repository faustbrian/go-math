// Package rational provides immutable normalized exact fractions. Mutable
// math/big inputs and accessors are copied, and value operations may be used
// concurrently without changing operands. The zero value represents zero.
//
// Context-taking arithmetic checks nil/cancellation and operand budgets before
// work, then admits the normalized result; math/big primitives are synchronous
// and cannot be interrupted mid-call. These bit bounds are not an allocation
// quota for every internal normalization step. Methods without limits do not
// apply a fresh budget; Decimal explicitly bounds fixed-scale conversion.
package rational

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	mathbits "math/bits"
	"strings"

	gomath "github.com/faustbrian/go-math"
)

// Rational is an immutable fraction reduced to coprime numerator and positive
// denominator. Its zero value represents 0/1; no signed zero is retained.
type Rational struct{ value big.Rat }

// Zero returns the canonical rational zero.
func Zero() Rational { return Rational{} }

// New constructs a reduced fraction from machine integers using DefaultLimits.
// A zero denominator returns ErrDivisionByZero; negative denominators
// normalize.
func New(numerator, denominator int64) (Rational, error) {
	return NewChecked(big.NewInt(numerator), big.NewInt(denominator), gomath.DefaultLimits())
}

// NewChecked copies and reduces non-nil components, making the denominator
// positive. A zero denominator returns ErrDivisionByZero. Component bit lengths
// are checked before reduction, so cancellation of large factors does not
// bypass MaxIntermediateBits. Typed components do not use the textual digit
// ceilings.
func NewChecked(numerator, denominator *big.Int, limits gomath.Limits) (Rational, error) {
	if numerator == nil || denominator == nil {
		return Rational{}, fmt.Errorf("%w: nil fraction component", gomath.ErrInvalidArgument)
	}
	if denominator.Sign() == 0 {
		return Rational{}, gomath.ErrDivisionByZero
	}
	if err := limits.Validate(); err != nil {
		return Rational{}, err
	}
	if numerator.BitLen() > limits.MaxIntermediateBits {
		return Rational{}, fmt.Errorf("%w: rational magnitude", gomath.ErrLimitExceeded)
	}
	if denominator.BitLen() > limits.MaxIntermediateBits {
		return Rational{}, fmt.Errorf("%w: rational magnitude", gomath.ErrLimitExceeded)
	}

	return fromBig(new(big.Rat).SetFrac(numerator, denominator)), nil
}

// FromBig constructs a Rational by defensively copying value.
func FromBig(value *big.Rat, limits gomath.Limits) (Rational, error) {
	if value == nil {
		return Rational{}, fmt.Errorf("%w: nil big.Rat", gomath.ErrInvalidArgument)
	}

	return NewChecked(value.Num(), value.Denom(), limits)
}

// Parse accepts a base-10 integer or numerator/denominator fraction with an
// optional minus on either component. It rejects whitespace, plus signs,
// multiple leading zeros, underscores and exponent notation. Fractions need not
// be reduced; a negative denominator is accepted and normalized.
//
// The raw byte ceiling is saturating 2*MaxInputDigits+3, checked before
// grammar. Each component has its own digit budget and stops at its first
// conclusive syntax/limit failure. A zero denominator returns
// ErrDivisionByZero.
func Parse(text string, limits gomath.Limits) (Rational, error) {
	if err := limits.Validate(); err != nil {
		return Rational{}, err
	}
	if len(text) > saturatedTwicePlus(limits.MaxInputDigits, 3) {
		return Rational{}, fmt.Errorf("%w: rational input bytes", gomath.ErrLimitExceeded)
	}
	numeratorEnd, err := scanIntegerComponent(
		text, 0, limits.MaxInputDigits, "rational numerator digits", true,
	)
	if err != nil {
		return Rational{}, err
	}
	numeratorText := text[:numeratorEnd]
	denominatorText := "1"
	if numeratorEnd < len(text) {
		denominatorStart := numeratorEnd + 1
		denominatorEnd, scanErr := scanIntegerComponent(
			text, denominatorStart, limits.MaxInputDigits,
			"rational denominator digits", false,
		)
		if scanErr != nil {
			return Rational{}, scanErr
		}
		denominatorText = text[denominatorStart:denominatorEnd]
	}
	numerator, _ := new(big.Int).SetString(numeratorText, 10)
	denominator, _ := new(big.Int).SetString(denominatorText, 10)

	return NewChecked(numerator, denominator, limits)
}

// Big returns a mutable copy of the normalized fraction.
func (r Rational) Big() *big.Rat { return new(big.Rat).Set(&r.value) }

// Numerator returns a mutable copy of the normalized numerator.
func (r Rational) Numerator() *big.Int { return new(big.Int).Set(r.value.Num()) }

// Denominator returns a mutable copy of the positive normalized denominator.
func (r Rational) Denominator() *big.Int { return new(big.Int).Set(r.value.Denom()) }

// String returns the reduced base-10 fraction, omitting /1 for integers. It
// does not apply a fresh output limit.
func (r Rational) String() string { return r.value.RatString() }

// MarshalText returns the canonical normalized fraction.
func (r Rational) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// MarshalJSON encodes the rational as a JSON string.
func (r Rational) MarshalJSON() ([]byte, error) { return json.Marshal(r.String()) }

// Sign returns -1, 0, or +1.
func (r Rational) Sign() int { return r.value.Sign() }

// Cmp compares r and other numerically.
func (r Rational) Cmp(other Rational) int { return r.value.Cmp(&other.value) }

// Equal reports numeric equality.
func (r Rational) Equal(other Rational) bool { return r.Cmp(other) == 0 }

// Neg returns -r.
func (r Rational) Neg() Rational { return fromBig(new(big.Rat).Neg(&r.value)) }

// Abs returns the absolute value of r.
func (r Rational) Abs() Rational { return fromBig(new(big.Rat).Abs(&r.value)) }

// Add returns r + other.
func (r Rational) Add(ctx context.Context, other Rational, limits gomath.Limits) (Rational, error) {
	return binary(ctx, &r.value, &other.value, limits, (*big.Rat).Add)
}

// Sub returns r - other.
func (r Rational) Sub(ctx context.Context, other Rational, limits gomath.Limits) (Rational, error) {
	return binary(ctx, &r.value, &other.value, limits, (*big.Rat).Sub)
}

// Mul returns r * other.
func (r Rational) Mul(ctx context.Context, other Rational, limits gomath.Limits) (Rational, error) {
	return binary(ctx, &r.value, &other.value, limits, (*big.Rat).Mul)
}

// Quo returns the exact r / other under operand/result bit bounds. A zero
// divisor returns ErrDivisionByZero after operand admission.
func (r Rational) Quo(ctx context.Context, other Rational, limits gomath.Limits) (Rational, error) {
	if err := validateContext(ctx, limits); err != nil {
		return Rational{}, err
	}
	if err := checkRationalOperands(limits, &r.value, &other.value); err != nil {
		return Rational{}, err
	}
	if other.Sign() == 0 {
		return Rational{}, gomath.ErrDivisionByZero
	}

	return checked(new(big.Rat).Quo(&r.value, &other.value), limits)
}

// Pow returns r raised to a signed integer exponent. Negative exponents invert
// the fraction; zero to a negative power returns ErrDivisionByZero. An exponent
// of zero returns one, including 0^0, after operand and exponent admission.
func (r Rational) Pow(ctx context.Context, exponent int64, limits gomath.Limits) (Rational, error) {
	if err := validateContext(ctx, limits); err != nil {
		return Rational{}, err
	}
	if err := checkRationalOperands(limits, &r.value); err != nil {
		return Rational{}, err
	}
	magnitude := exponentMagnitude(exponent)
	if magnitude > limits.MaxPowerExponent {
		return Rational{}, fmt.Errorf("%w: power exponent", gomath.ErrLimitExceeded)
	}
	if isNegative(exponent) && r.Sign() == 0 {
		return Rational{}, gomath.ErrDivisionByZero
	}
	if powerExceedsBits(r.value.Num(), magnitude, limits.MaxIntermediateBits) {
		return Rational{}, fmt.Errorf("%w: rational power", gomath.ErrLimitExceeded)
	}
	if powerExceedsBits(r.value.Denom(), magnitude, limits.MaxIntermediateBits) {
		return Rational{}, fmt.Errorf("%w: rational power", gomath.ErrLimitExceeded)
	}
	numerator := new(big.Int).Exp(r.value.Num(), new(big.Int).SetUint64(magnitude), nil)
	denominator := new(big.Int).Exp(r.value.Denom(), new(big.Int).SetUint64(magnitude), nil)
	if isNegative(exponent) {
		numerator, denominator = denominator, numerator
	}

	return checked(new(big.Rat).SetFrac(numerator, denominator), limits)
}

func powerExceedsBits(value *big.Int, exponent uint64, maximum int) bool {
	bits := value.BitLen()
	if exponent == 0 {
		return false
	}
	if bits == 0 {
		return false
	}

	return uint64(bits-1) > (uint64(maximum)-1)/exponent // #nosec G115 -- BitLen zero was handled above; Pow validates a positive host-int maximum before calling this helper.
}

// Decimal returns a base-10 string with exactly scale fractional places, using
// mode to round the exact fraction once. Scale must be nonnegative and at most
// MaxDecimalExpansion; the power-of-ten and result must fit intermediate
// bounds. The output length must be at most MaxOutputDigits+2 bytes.
//
// A nonzero discarded remainder raises Rounded and Inexact; exact conversion
// raises neither. The method is synchronous and has no cancellation parameter.
func (r Rational) Decimal(scale int, mode gomath.RoundingMode, limits gomath.Limits) (string, gomath.Condition, error) {
	if err := limits.Validate(); err != nil {
		return "", 0, err
	}
	if scale < 0 {
		return "", 0, fmt.Errorf("%w: decimal expansion", gomath.ErrLimitExceeded)
	}
	if scale > limits.MaxDecimalExpansion {
		return "", 0, fmt.Errorf("%w: decimal expansion", gomath.ErrLimitExceeded)
	}
	if !mode.Valid() {
		return "", 0, fmt.Errorf("%w: rounding mode", gomath.ErrInvalidArgument)
	}
	if r.value.Num().BitLen() > limits.MaxIntermediateBits {
		return "", 0, fmt.Errorf("%w: decimal expansion intermediate", gomath.ErrLimitExceeded)
	}
	if r.value.Denom().BitLen() > limits.MaxIntermediateBits {
		return "", 0, fmt.Errorf("%w: decimal expansion intermediate", gomath.ErrLimitExceeded)
	}
	if decimalExpansionBits(r.value.Num().BitLen(), scale) > uint64(limits.MaxIntermediateBits) { // #nosec G115 -- Limits.Validate has admitted a positive host-int bit budget, which fits uint64.
		return "", 0, fmt.Errorf("%w: decimal expansion intermediate", gomath.ErrLimitExceeded)
	}
	absNumerator := new(big.Int).Abs(r.value.Num())
	scaled := new(big.Int).Mul(absNumerator, pow10(scale))
	// The logarithmic preflight bounds allocation to the budget plus at most
	// one multiplication carry bit. Do not let that carry escape the limit.
	if scaled.BitLen() > limits.MaxIntermediateBits {
		return "", 0, fmt.Errorf("%w: decimal expansion intermediate", gomath.ErrLimitExceeded)
	}
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(scaled, r.value.Denom(), remainder)
	conditions := gomath.Condition(0)
	if remainder.Sign() != 0 {
		conditions = gomath.ConditionRounded | gomath.ConditionInexact
		if shouldIncrement(quotient, remainder, r.value.Denom(), r.Sign(), mode) {
			quotient.Add(quotient, big.NewInt(1))
		}
	}
	text := quotient.String()
	if scale > 0 {
		if len(text) <= scale {
			text = strings.Repeat("0", scale-len(text)+1) + text
		}
		text = text[:len(text)-scale] + "." + text[len(text)-scale:]
	}
	if r.Sign() == -1 && quotient.Sign() != 0 {
		text = "-" + text
	}
	if len(text) > limits.MaxOutputDigits+2 {
		return "", 0, fmt.Errorf("%w: decimal output", gomath.ErrLimitExceeded)
	}

	return text, conditions, nil
}

// Min returns the lesser operand.
func Min(left, right Rational) Rational {
	switch left.Cmp(right) {
	case -1:
		return left
	default:
		return right
	}
}

// Max returns the greater operand.
func Max(left, right Rational) Rational {
	switch left.Cmp(right) {
	case 1:
		return left
	default:
		return right
	}
}

// Clamp restricts value to the inclusive interval [minimum, maximum]. An
// inverted interval returns ErrInvalidArgument.
func Clamp(value, minimum, maximum Rational) (Rational, error) {
	if minimum.Cmp(maximum) > 0 {
		return Rational{}, fmt.Errorf("%w: inverted clamp interval", gomath.ErrInvalidArgument)
	}

	return Max(minimum, Min(value, maximum)), nil
}

func fromBig(value *big.Rat) Rational {
	var result Rational
	result.value.Set(value)

	return result
}

func binary(ctx context.Context, left, right *big.Rat, limits gomath.Limits, operation func(*big.Rat, *big.Rat, *big.Rat) *big.Rat) (Rational, error) {
	if err := validateContext(ctx, limits); err != nil {
		return Rational{}, err
	}
	if err := checkRationalOperands(limits, left, right); err != nil {
		return Rational{}, err
	}

	return checked(operation(new(big.Rat), left, right), limits)
}

func checkRationalOperands(limits gomath.Limits, values ...*big.Rat) error {
	for _, value := range values {
		if value.Num().BitLen() > limits.MaxIntermediateBits {
			return fmt.Errorf("%w: rational operand", gomath.ErrLimitExceeded)
		}
		if value.Denom().BitLen() > limits.MaxIntermediateBits {
			return fmt.Errorf("%w: rational operand", gomath.ErrLimitExceeded)
		}
	}

	return nil
}

func checked(value *big.Rat, limits gomath.Limits) (Rational, error) {
	if value.Num().BitLen() > limits.MaxIntermediateBits {
		return Rational{}, fmt.Errorf("%w: rational result", gomath.ErrLimitExceeded)
	}
	if value.Denom().BitLen() > limits.MaxIntermediateBits {
		return Rational{}, fmt.Errorf("%w: rational result", gomath.ErrLimitExceeded)
	}

	return fromBig(value), nil
}

func validateContext(ctx context.Context, limits gomath.Limits) error {
	if ctx == nil {
		return fmt.Errorf("%w: nil context", gomath.ErrInvalidArgument)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	return limits.Validate()
}

func scanIntegerComponent(text string, start, maximumDigits int, limitName string, allowSlash bool) (int, error) {
	if start >= len(text) {
		return 0, gomath.ErrInvalidSyntax
	}
	index := start
	if text[index] == '-' {
		index++
	}
	if index >= len(text) || text[index] == '/' {
		return 0, gomath.ErrInvalidSyntax
	}
	digits := 0
	leadingZero := false
	for index < len(text) {
		character := text[index]
		if character == '/' && allowSlash {
			return index, nil
		}
		if character < '0' || character > '9' {
			return 0, gomath.ErrInvalidSyntax
		}
		if leadingZero {
			return 0, gomath.ErrInvalidSyntax
		}
		if digits >= maximumDigits {
			return 0, fmt.Errorf("%w: %s", gomath.ErrLimitExceeded, limitName)
		}
		if digits == 0 {
			leadingZero = character == '0'
		}
		digits++
		index++
	}

	return index, nil
}

func validInteger(text string, maximumDigits int) bool {
	end, err := scanIntegerComponent(text, 0, maximumDigits, "rational digits", false)

	return err == nil && end == len(text)
}

func saturatedTwicePlus(value, overhead int) int {
	maximum := int(^uint(0) >> 1)
	if value >= (maximum-overhead)/2+1 {
		return maximum
	}

	return 2*value + overhead
}

func exponentMagnitude(exponent int64) uint64 {
	mask := uint64(exponent >> 63) // #nosec G115 -- Arithmetic sign extension intentionally becomes an all-zero or all-one unsigned mask.

	return (uint64(exponent) ^ mask) - mask // #nosec G115 -- Two's-complement unsigned arithmetic computes the full int64 magnitude, including MinInt64.
}

func isNegative(value int64) bool { return uint64(value)>>63 == 1 } // #nosec G115 -- Two's-complement conversion intentionally exposes the int64 sign bit.

func decimalExpansionBits(numeratorBits, scale int) uint64 {
	const maximum = ^uint64(0)
	const billion = uint64(1_000_000_000)
	const bitsPerBillion = uint64(3_321_928_095) // Upper bound on log2(10).

	bits := uint64(numeratorBits)  // #nosec G115 -- The sole caller supplies nonnegative big.Int.BitLen, which fits uint64.
	decimalPlaces := uint64(scale) // #nosec G115 -- Decimal rejects negative scale before this helper; a nonnegative host int fits uint64.
	whole := decimalPlaces / billion
	high, growth := mathbits.Mul64(whole, bitsPerBillion)
	if high != 0 {
		return maximum
	}
	fraction := decimalPlaces % billion * bitsPerBillion / billion
	total, carry := mathbits.Add64(bits, growth, 0)
	if carry != 0 {
		return maximum
	}
	total, carry = mathbits.Add64(total, fraction, 0)
	if carry != 0 {
		return maximum
	}
	return total
}

func pow10(exponent int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exponent)), nil)
}

func shouldIncrement(quotient, remainder, denominator *big.Int, sign int, mode gomath.RoundingMode) bool {
	switch mode {
	case gomath.RoundDown:
		return false
	case gomath.RoundUp:
		return true
	case gomath.RoundCeiling:
		return sign > 0
	case gomath.RoundFloor:
		return sign < 0
	case gomath.RoundHalfEven, gomath.RoundHalfUp, gomath.RoundHalfDown:
		// Half modes compare the remainder with half the denominator below.
	}
	comparison := new(big.Int).Lsh(new(big.Int).Set(remainder), 1).Cmp(denominator)
	if comparison > 0 {
		return true
	}
	if comparison < 0 {
		return false
	}
	if mode == gomath.RoundHalfUp {
		return true
	}
	if mode == gomath.RoundHalfDown {
		return false
	}

	return quotient.Bit(0) == 1
}
