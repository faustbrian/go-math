// Package decimal provides immutable finite base-10 decimals with explicit
// precision, rounding, exponent, trap, condition and resource policies. Exact
// methods do not round; Context methods use significant decimal digits, and
// Quantize/QuantizedQuo use fractional scale. These are distinct boundaries.
//
// The package supports the finite arithmetic subset recorded in the repository
// specification decisions, informed by General Decimal Arithmetic 1.70. It does
// not support NaN, infinity or signed-zero identity, or claim full IEEE
// conformance.
//
// Mutable coefficients and accessors are copied. Value operations may share
// operands concurrently; pointer unmarshalling requires exclusive receiver
// access. Context-taking work checks nil/cancellation before admission, but
// synchronous math/big operations cannot be interrupted mid-call. Methods
// without a limits argument do not impose a fresh work budget.
package decimal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	gomath "github.com/faustbrian/go-math"
)

var (
	// ErrInvalid aliases the shared ErrInvalidSyntax for rejected decimal grammar.
	ErrInvalid = gomath.ErrInvalidSyntax
	// ErrDivisionByZero aliases the shared division-by-zero sentinel.
	ErrDivisionByZero = gomath.ErrDivisionByZero
	// ErrNonTerminating aliases ErrConversion for a non-terminating exact
	// quotient.
	ErrNonTerminating = gomath.ErrConversion
	// ErrLimit aliases ErrLimitExceeded for crossed decimal resource bounds.
	ErrLimit = gomath.ErrLimitExceeded
)

// RoundingMode is the shared math rounding contract.
type RoundingMode = gomath.RoundingMode

const (
	// HalfEven aliases RoundHalfEven: nearest, ties to an even retained digit.
	HalfEven = gomath.RoundHalfEven
	// HalfUp aliases RoundHalfUp: nearest, ties away from zero.
	HalfUp = gomath.RoundHalfUp
	// HalfDown aliases RoundHalfDown: nearest, ties toward zero.
	HalfDown = gomath.RoundHalfDown
	// Down aliases RoundDown: toward zero.
	Down = gomath.RoundDown
	// Up aliases RoundUp: away from zero.
	Up = gomath.RoundUp
	// Ceiling aliases RoundCeiling: toward positive infinity.
	Ceiling = gomath.RoundCeiling
	// Floor aliases RoundFloor: toward negative infinity.
	Floor = gomath.RoundFloor
)

// ParseOptions controls the finite-decimal grammar. A minus sign is always
// accepted; other syntax extensions require explicit opt-in. Limits is
// mandatory.
type ParseOptions struct {
	// AllowExponent admits e/E notation with an optionally signed decimal
	// exponent.
	AllowExponent bool
	// AllowPlus admits a leading + on the mantissa.
	AllowPlus bool
	// AllowUnderscores admits separators only between mantissa digits.
	AllowUnderscores bool
	// AllowLeadingZeros admits multiple leading integer zeros.
	AllowLeadingZeros bool
	// AllowWhitespace trims surrounding Unicode whitespace after raw-byte
	// admission.
	AllowWhitespace bool
	// AllowBarePoint admits a mantissa point with digits on only one side, as
	// in ".5" or "5.", including before an exponent such as "5.e3". The
	// mantissa still needs at least one digit, so "." and ".e3" are rejected.
	// "5." has scale zero and ".50" has scale two.
	AllowBarePoint bool
	// Limits must pass Validate; an all-zero parser value is invalid.
	Limits gomath.Limits
}

// Context defines finite-precision decimal arithmetic. Precision counts
// significant base-10 coefficient digits, not fractional places. Operands are
// not pre-rounded: Add, Sub and Mul first compute exact bounded intermediates.
//
// The exponent bounds apply to nonzero adjusted exponents (coefficient digits
// plus stored exponent minus one). Overflow produces a finite value at the
// maximum permitted magnitude with Overflow, Rounded and Inexact, unless a
// resource bound rejects it. Subnormal rounding uses MinExponent-Precision+1 as
// its minimum stored exponent. The zero Context is invalid; zero exponent
// bounds mean [0, 0], not defaults.
type Context struct {
	// Precision must be positive and within MaxPrecision and MaxIntermediateBits.
	Precision uint32
	// MinExponent is the inclusive minimum adjusted exponent for normal results.
	MinExponent int32
	// MaxExponent is the inclusive maximum adjusted exponent; it must be at least
	// MinExponent.
	MaxExponent int32
	// Rounding selects one of the seven shared modes; zero means HalfEven.
	Rounding RoundingMode
	// Traps selects raised result flags that return ErrTrappedCondition with the
	// result intact. DivisionByZero instead returns ErrDivisionByZero directly.
	Traps gomath.Condition
	// Limits uses DefaultLimits only when the entire value is zero; otherwise
	// every field must be positive.
	Limits gomath.Limits
}

// Result contains a decimal and the conditions raised while producing it. A
// trapped-condition error retains this result. Other failures generally return
// a zero Result; division by zero retains its DivisionByZero condition.
type Result struct {
	// Value is the finite result, also retained when a result condition is
	// trapped.
	Value Decimal
	// Conditions records raised flags; zero denotes an exact, unrounded result.
	Conditions gomath.Condition
}

// Decimal is an immutable coefficient multiplied by 10^exponent. Its zero value
// has coefficient and exponent zero. Equal is numerical; SameRepresentation
// also compares the exponent. Zero has no sign but may retain a nonzero
// exponent.
type Decimal struct {
	coefficient big.Int
	exponent    int32
}

// New constructs an integral Decimal.
func New(value int64) Decimal {
	var coefficient big.Int
	coefficient.SetInt64(value)

	return fromBig(&coefficient, 0)
}

// FromBig copies a non-nil coefficient and preserves the supplied exponent,
// including trailing-zero and zero representations. It validates limits and
// checks exponent magnitude, coefficient digits/bits and rendered output
// digits.
func FromBig(coefficient *big.Int, exponent int32, limits gomath.Limits) (Decimal, error) {
	if coefficient == nil {
		return Decimal{}, fmt.Errorf("%w: nil coefficient", gomath.ErrInvalidArgument)
	}
	if err := limits.Validate(); err != nil {
		return Decimal{}, err
	}
	if exponentMagnitude(exponent) > uint32(limits.MaxExponentMagnitude) { // #nosec G115 -- Limits.Validate has admitted a positive int32 maximum, which fits uint32.
		return Decimal{}, fmt.Errorf("%w: decimal exponent", gomath.ErrLimitExceeded)
	}
	if decimalDigits(coefficient) > limits.MaxInputDigits || coefficient.BitLen() > limits.MaxIntermediateBits {
		return Decimal{}, fmt.Errorf("%w: decimal coefficient", gomath.ErrLimitExceeded)
	}
	if outputDigits(coefficient, exponent) > limits.MaxOutputDigits {
		return Decimal{}, fmt.Errorf("%w: decimal output", gomath.ErrLimitExceeded)
	}

	return fromBig(coefficient, exponent), nil
}

// Parse parses a strict non-exponent decimal using DefaultLimits. Digits must
// precede an optional decimal point and, if it is present, follow it. A leading
// minus is accepted, but plus, whitespace, underscores and multiple leading
// zeros are not.
func Parse(input string) (Decimal, error) {
	return ParseWithOptions(input, ParseOptions{Limits: gomath.DefaultLimits()})
}

// ParseWithOptions parses a finite decimal with explicit grammar and valid
// limits. NaN, infinity and signed-zero identity are not supported.
//
// Raw admission uses saturating 2*MaxInputDigits+64 bytes before optional
// trimming. The mantissa shares one digit budget across integer and fractional
// digits. Exponent syntax, when enabled, is bounded to eleven token bytes and
// the configured exponent range. Parsing stops at the first conclusive syntax
// or limit rejection; errors do not echo input.
func ParseWithOptions(input string, options ParseOptions) (Decimal, error) {
	if err := options.Limits.Validate(); err != nil {
		return Decimal{}, err
	}
	if len(input) > saturatedTwicePlus(options.Limits.MaxInputDigits, 64) {
		return Decimal{}, fmt.Errorf("%w: decimal input bytes", gomath.ErrLimitExceeded)
	}
	if input == "" {
		return Decimal{}, ErrInvalid
	}
	if options.AllowWhitespace {
		input = strings.TrimSpace(input)
	} else if strings.TrimSpace(input) != input {
		return Decimal{}, ErrInvalid
	}
	if input == "" {
		return Decimal{}, ErrInvalid
	}

	negative := false
	switch input[0] {
	case '-':
		negative = true
		input = input[1:]
	case '+':
		if !options.AllowPlus {
			return Decimal{}, ErrInvalid
		}
		input = input[1:]
	}
	if input == "" {
		return Decimal{}, ErrInvalid
	}

	digits, fractionCount, parsedExponent, err := scanParsedDecimal(input, options)
	if err != nil {
		return Decimal{}, err
	}
	exponent64 := int64(parsedExponent) - int64(fractionCount)
	exponent, err := checkedExponent(exponent64, options.Limits.MaxExponentMagnitude)
	if err != nil {
		return Decimal{}, err
	}
	var coefficient big.Int
	coefficient.SetString(digits, 10)
	if negative {
		coefficient.Neg(&coefficient)
	}

	return FromBig(&coefficient, exponent, options.Limits)
}

// MustParse applies Parse to a trusted constant and panics on any error,
// including a crossed default resource limit. Use Parse for untrusted input.
func MustParse(input string) Decimal {
	value, err := Parse(input)
	if err != nil {
		panic(err)
	}

	return value
}

// Coefficient returns a mutable copy of the coefficient.
func (d Decimal) Coefficient() *big.Int { return new(big.Int).Set(&d.coefficient) }

// Exponent returns the base-10 exponent.
func (d Decimal) Exponent() int32 { return d.exponent }

// Scale returns the number of fractional places, or a negative value when the
// representation has a positive exponent.
func (d Decimal) Scale() int32 { return -d.exponent }

// String returns the exact expanded, non-exponent representation, retaining
// fractional trailing zeros. Positive-exponent zero expands to multiple zeros;
// MarshalText instead canonicalizes that zero. String has no fresh limits
// argument.
func (d Decimal) String() string {
	negative := d.coefficient.Sign() < 0
	digits := new(big.Int).Abs(&d.coefficient).String()
	if d.exponent >= 0 {
		digits += strings.Repeat("0", int(d.exponent))
	} else if int(-d.exponent) >= len(digits) {
		digits = "0." + strings.Repeat("0", int(-d.exponent)-len(digits)) + digits
	} else {
		point := len(digits) + int(d.exponent)
		digits = digits[:point] + "." + digits[point:]
	}
	if negative {
		return "-" + digits
	}

	return digits
}

// BigRat returns the exact value as an independent mutable rational. Conversion
// may construct exponent-sized powers of ten and has no fresh resource budget.
func (d Decimal) BigRat() *big.Rat {
	if d.exponent == 0 {
		return new(big.Rat).SetInt(&d.coefficient)
	}
	magnitude := exponentMagnitude(d.exponent)
	if uint32(d.exponent)>>31 == 0 { // #nosec G115 -- Two's-complement conversion intentionally exposes the int32 sign bit.
		return new(big.Rat).SetInt(new(big.Int).Mul(&d.coefficient, pow10(magnitude)))
	}

	return new(big.Rat).SetFrac(&d.coefficient, pow10(magnitude))
}

// Sign returns -1, 0, or +1.
func (d Decimal) Sign() int { return d.coefficient.Sign() }

// IsZero reports numeric zero.
func (d Decimal) IsZero() bool { return d.Sign() == 0 }

// Neg returns -d while retaining its exponent.
func (d Decimal) Neg() Decimal { return fromBig(new(big.Int).Neg(&d.coefficient), d.exponent) }

// Abs returns |d| while retaining its exponent.
func (d Decimal) Abs() Decimal { return fromBig(new(big.Int).Abs(&d.coefficient), d.exponent) }

// Cmp compares decimals numerically without converting through binary floating
// point.
func (d Decimal) Cmp(other Decimal) int {
	if d.Sign() != other.Sign() {
		return compareInts(d.Sign(), other.Sign())
	}
	if d.Sign() == 0 {
		return 0
	}
	dAdjusted := int64(decimalDigits(&d.coefficient)) + int64(d.exponent)
	oAdjusted := int64(decimalDigits(&other.coefficient)) + int64(other.exponent)
	if dAdjusted != oAdjusted {
		comparison := compareInt64(dAdjusted, oAdjusted)

		switch d.Sign() {
		case -1:
			return -comparison
		default:
			return comparison
		}
	}
	left, right, _ := align(d, other)

	return left.Cmp(right)
}

// Equal reports numeric equality.
func (d Decimal) Equal(other Decimal) bool { return d.Cmp(other) == 0 }

// SameRepresentation reports equal coefficients and exponents.
func (d Decimal) SameRepresentation(other Decimal) bool {
	return d.exponent == other.exponent && d.coefficient.Cmp(&other.coefficient) == 0
}

// AddExact returns the exact sum, aligned to the smaller stored exponent, under
// explicit coefficient, exponent-alignment and output bounds.
func (d Decimal) AddExact(ctx context.Context, other Decimal, limits gomath.Limits) (Decimal, error) {
	return exactAdd(ctx, d, other, limits, false)
}

// SubExact returns the exact difference with the same alignment and resource
// policy as AddExact.
func (d Decimal) SubExact(ctx context.Context, other Decimal, limits gomath.Limits) (Decimal, error) {
	return exactAdd(ctx, d, other, limits, true)
}

// MulExact returns the exact coefficient product with the exponents added,
// rejecting crossed intermediate, exponent and output budgets without rounding.
func (d Decimal) MulExact(ctx context.Context, other Decimal, limits gomath.Limits) (Decimal, error) {
	if err := validateWork(ctx, limits); err != nil {
		return Decimal{}, err
	}
	if err := checkDecimalOperands(limits, d, other); err != nil {
		return Decimal{}, err
	}
	exponent := int64(d.exponent) + int64(other.exponent)
	if exponent < -int64(limits.MaxExponentMagnitude) || exponent > int64(limits.MaxExponentMagnitude) {
		return Decimal{}, fmt.Errorf("%w: product exponent", ErrLimit)
	}
	if d.coefficient.BitLen()+other.coefficient.BitLen() > limits.MaxIntermediateBits+1 {
		return Decimal{}, fmt.Errorf("%w: product coefficient", ErrLimit)
	}

	return FromBig(new(big.Int).Mul(&d.coefficient, &other.coefficient), int32(exponent), limits) // #nosec G115 -- The product exponent was checked against the validated positive int32 maximum above.
}

// QuoExact returns an exact terminating base-10 quotient. After reduction, a
// denominator with factors other than two and five returns ErrNonTerminating
// (the shared ErrConversion). A zero divisor returns ErrDivisionByZero. The
// quotient is numerical, not a promise to retain either operand's scale.
func (d Decimal) QuoExact(ctx context.Context, other Decimal, limits gomath.Limits) (Decimal, error) {
	if err := validateWork(ctx, limits); err != nil {
		return Decimal{}, err
	}
	if err := checkDecimalOperands(limits, d, other); err != nil {
		return Decimal{}, err
	}
	if other.IsZero() {
		return Decimal{}, ErrDivisionByZero
	}
	numerator := new(big.Int).Set(&d.coefficient)
	denominator := new(big.Int).Set(&other.coefficient)
	if denominator.Sign() == -1 {
		numerator.Neg(numerator)
		denominator.Neg(denominator)
	}
	gcd := new(big.Int).GCD(nil, nil, new(big.Int).Abs(numerator), denominator)
	numerator.Quo(numerator, gcd)
	denominator.Quo(denominator, gcd)
	twos := removeFactor(denominator, 2)
	fives := removeFactor(denominator, 5)
	if denominator.Cmp(big.NewInt(1)) != 0 {
		return Decimal{}, ErrNonTerminating
	}
	scale := max(twos, fives)
	scaled, err := multiplyPowerLimited(numerator, 2, scale-twos, limits)
	if err != nil {
		return Decimal{}, err
	}
	numerator = scaled
	scaled, err = multiplyPowerLimited(numerator, 5, scale-fives, limits)
	if err != nil {
		return Decimal{}, err
	}
	numerator = scaled
	exponent := int64(d.exponent) - int64(other.exponent) - int64(scale)
	if exponent < -int64(limits.MaxExponentMagnitude) || exponent > int64(limits.MaxExponentMagnitude) {
		return Decimal{}, fmt.Errorf("%w: quotient exponent", ErrLimit)
	}

	return FromBig(numerator, int32(exponent), limits) // #nosec G115 -- The quotient exponent was checked against the validated positive int32 maximum above.
}

// Add performs context-rounded addition.
func (c Context) Add(ctx context.Context, left, right Decimal) (Result, error) {
	limits, err := c.validate(ctx)
	if err != nil {
		return Result{}, err
	}
	exact, err := left.AddExact(ctx, right, limits)
	if err != nil {
		return Result{}, err
	}
	return c.apply(exact, limits)
}

// Sub performs context-rounded subtraction.
func (c Context) Sub(ctx context.Context, left, right Decimal) (Result, error) {
	limits, err := c.validate(ctx)
	if err != nil {
		return Result{}, err
	}
	exact, err := left.SubExact(ctx, right, limits)
	if err != nil {
		return Result{}, err
	}

	return c.apply(exact, limits)
}

// Mul performs context-rounded multiplication.
func (c Context) Mul(ctx context.Context, left, right Decimal) (Result, error) {
	limits, err := c.validate(ctx)
	if err != nil {
		return Result{}, err
	}
	exact, err := left.MulExact(ctx, right, limits)
	if err != nil {
		return Result{}, err
	}

	return c.apply(exact, limits)
}

// Quo rounds the exact ratio to context precision without pre-rounding
// operands. A zero divisor, including 0/0, returns ErrDivisionByZero and
// DivisionByZero, not a fabricated infinity/NaN or a trapped-condition error.
func (c Context) Quo(ctx context.Context, numerator, denominator Decimal) (Result, error) {
	limits, err := c.validate(ctx)
	if err != nil {
		return Result{}, err
	}
	if err := checkDecimalOperands(limits, numerator, denominator); err != nil {
		return Result{}, err
	}
	if denominator.IsZero() {
		result := Result{Conditions: gomath.ConditionDivisionByZero}

		return result, ErrDivisionByZero
	}
	if numerator.IsZero() {
		return c.apply(Decimal{}, limits)
	}
	result, conditions, err := divide(
		numerator, denominator, c.Precision, c.Rounding, limits,
		decimalDigits(&numerator.coefficient) > int(c.Precision) ||
			decimalDigits(&denominator.coefficient) > int(c.Precision),
	)
	if err != nil {
		return Result{}, err
	}

	return c.finish(result, conditions, limits)
}

// Apply rounds value to the context without another arithmetic operation.
func (c Context) Apply(ctx context.Context, value Decimal) (Result, error) {
	limits, err := c.validate(ctx)
	if err != nil {
		return Result{}, err
	}
	if err := checkDecimalOperands(limits, value); err != nil {
		return Result{}, err
	}

	return c.apply(value, limits)
}

// Quantize rounds or pads d to exactly scale fractional places (exponent
// -scale). A negative scale rounds to positions left of the point. Discarding
// coefficient digits raises Rounded even if they are all zero; a nonzero
// remainder also raises Inexact. Exact padding raises neither. No context trap
// mask is applied.
func (d Decimal) Quantize(
	ctx context.Context,
	scale int32,
	mode RoundingMode,
	limits gomath.Limits,
) (Result, error) {
	if err := validateWork(ctx, limits); err != nil {
		return Result{}, err
	}
	if err := checkDecimalOperands(limits, d); err != nil {
		return Result{}, err
	}
	if !mode.Valid() {
		return Result{}, fmt.Errorf("%w: rounding mode", gomath.ErrInvalidArgument)
	}
	targetExponent64 := -int64(scale)
	targetExponent, err := checkedExponent(targetExponent64, limits.MaxExponentMagnitude)
	if err != nil {
		return Result{}, fmt.Errorf("%w: quantize exponent", ErrLimit)
	}
	if d.IsZero() {
		value, err := FromBig(new(big.Int), targetExponent, limits)

		return Result{Value: value}, err
	}
	if d.exponent >= targetExponent {
		shift := uint32(d.exponent - targetExponent)     // #nosec G115 -- Ordered admitted int32 exponents differ by at most 2^32-2; unsigned conversion preserves the full difference.
		if shift > uint32(limits.MaxExponentMagnitude) { // #nosec G115 -- validateWork has admitted a positive int32 maximum, which fits uint32.
			return Result{}, fmt.Errorf("%w: quantize padding", ErrLimit)
		}
		coefficient, err := scaleCoefficient(&d.coefficient, shift, limits)
		if err != nil {
			return Result{}, err
		}
		value, err := FromBig(coefficient, targetExponent, limits)

		return Result{Value: value}, err
	}

	drop := uint32(targetExponent - d.exponent)     // #nosec G115 -- Ordered admitted int32 exponents differ by at most 2^32-2; unsigned conversion preserves the full difference.
	if drop > uint32(limits.MaxExponentMagnitude) { // #nosec G115 -- validateWork has admitted a positive int32 maximum, which fits uint32.
		return Result{}, fmt.Errorf("%w: quantize rounding", ErrLimit)
	}
	coefficient, conditions := roundCoefficient(&d.coefficient, drop, mode)
	value, err := FromBig(coefficient, targetExponent, limits)
	if err != nil {
		return Result{}, err
	}

	return Result{Value: value, Conditions: conditions}, nil
}

// QuantizedQuo rounds the exact quotient once to exponent -scale, avoiding
// precision-rounding followed by scale-rounding. Negative scales are supported.
// A nonzero remainder raises Rounded and Inexact; exact division raises
// neither. A zero divisor returns ErrDivisionByZero with DivisionByZero; no
// traps apply.
func QuantizedQuo(
	ctx context.Context,
	numerator Decimal,
	denominator Decimal,
	scale int32,
	mode RoundingMode,
	limits gomath.Limits,
) (Result, error) {
	if err := validateWork(ctx, limits); err != nil {
		return Result{}, err
	}
	if err := checkDecimalOperands(limits, numerator, denominator); err != nil {
		return Result{}, err
	}
	if !mode.Valid() {
		return Result{}, fmt.Errorf("%w: rounding mode", gomath.ErrInvalidArgument)
	}
	if denominator.IsZero() {
		return Result{Conditions: gomath.ConditionDivisionByZero}, ErrDivisionByZero
	}
	targetExponent64 := -int64(scale)
	targetExponent, err := checkedExponent(targetExponent64, limits.MaxExponentMagnitude)
	if err != nil {
		return Result{}, fmt.Errorf("%w: quotient exponent", ErrLimit)
	}
	if numerator.IsZero() {
		value, err := FromBig(new(big.Int), targetExponent, limits)

		return Result{Value: value}, err
	}

	n := new(big.Int).Abs(&numerator.coefficient)
	d := new(big.Int).Abs(&denominator.coefficient)
	shift := int64(numerator.exponent) - int64(denominator.exponent) - targetExponent64
	if shift > int64(limits.MaxExponentMagnitude) || shift < -int64(limits.MaxExponentMagnitude) {
		return Result{}, fmt.Errorf("%w: quotient scale", ErrLimit)
	}
	switch compareInt64(shift, 0) {
	case 1:
		n, err = scaleCoefficient(n, uint32(shift), limits) // #nosec G115 -- The positive shift was checked against the validated int32 exponent maximum above.
	case -1:
		d, err = scaleCoefficient(d, uint32(-shift), limits) // #nosec G115 -- The negative shift's magnitude was checked against the validated int32 exponent maximum above.
	}
	if err != nil {
		return Result{}, err
	}

	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(n, d, remainder)
	conditions := gomath.Condition(0)
	negative := numerator.Sign() != denominator.Sign()
	sign := 1
	if negative {
		sign = -1
	}
	if remainder.Sign() != 0 {
		conditions = gomath.ConditionRounded | gomath.ConditionInexact
		if shouldIncrement(quotient, remainder, d, sign, mode) {
			quotient.Add(quotient, big.NewInt(1))
		}
	}
	if negative {
		quotient.Neg(quotient)
	}
	value, err := FromBig(quotient, targetExponent, limits)
	if err != nil {
		return Result{}, err
	}

	return Result{Value: value, Conditions: conditions}, nil
}

// Clamp restricts d to the inclusive numeric interval [minimum, maximum]. An
// inverted interval returns ErrInvalid (the shared ErrInvalidSyntax). At an
// equal bound, d's own representation is retained.
func (d Decimal) Clamp(minimum, maximum Decimal) (Decimal, error) {
	if minimum.Cmp(maximum) > 0 {
		return Decimal{}, fmt.Errorf("%w: minimum exceeds maximum", ErrInvalid)
	}
	if d.Cmp(minimum) < 0 {
		return minimum, nil
	}
	if d.Cmp(maximum) > 0 {
		return maximum, nil
	}

	return d, nil
}

// MarshalText returns expanded base-10 text, canonicalizing positive-exponent
// zero to "0". It preserves numeric value, not arbitrary coefficient/exponent
// identity; use the binary codec when SameRepresentation is required.
func (d Decimal) MarshalText() ([]byte, error) { return []byte(d.canonicalText()), nil }

// UnmarshalText parses strict text with DefaultLimits into a non-nil receiver.
// Failure leaves the receiver unchanged; success copies the value and retains
// no input bytes. Mutation requires exclusive access to the receiver.
func (d *Decimal) UnmarshalText(text []byte) error {
	if d == nil {
		return fmt.Errorf("%w: nil Decimal receiver", gomath.ErrInvalidArgument)
	}
	value, err := Parse(string(text))
	if err != nil {
		return err
	}
	*d = value

	return nil
}

// MarshalJSON emits MarshalText's form as a JSON string, never a JSON number.
// It preserves numeric value rather than arbitrary representation identity.
func (d Decimal) MarshalJSON() ([]byte, error) { return json.Marshal(d.canonicalText()) }

// UnmarshalJSON decodes a JSON string and applies Parse with DefaultLimits.
// Numeric tokens are rejected. Raw wire bytes are bounded before string
// decoding with allowance for six-byte Unicode escapes. A nil receiver is
// invalid; errors leave the receiver unchanged. Success retains no input and
// requires exclusive receiver access.
func (d *Decimal) UnmarshalJSON(data []byte) error {
	if d == nil {
		return fmt.Errorf("%w: nil Decimal receiver", gomath.ErrInvalidArgument)
	}
	if len(data) == 0 || data[0] != '"' {
		return ErrInvalid
	}
	// Each decoded ASCII byte can occupy six bytes as a JSON Unicode escape.
	// Divide instead of multiplying the parser bound to avoid size overflow.
	if (len(data)-2)/6 > saturatedTwicePlus(gomath.DefaultLimits().MaxInputDigits, 64) {
		return fmt.Errorf("%w: decimal JSON bytes", ErrLimit)
	}
	var text string
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&text); err != nil {
		return fmt.Errorf("%w: malformed JSON string", ErrInvalid)
	}
	if decoder.More() {
		return ErrInvalid
	}

	return d.UnmarshalText([]byte(text))
}

func (d Decimal) canonicalText() string {
	if d.IsZero() {
		zeroText := [2]string{"0", d.String()}

		return zeroText[uint32(d.exponent)>>31] // #nosec G115 -- Two's-complement conversion intentionally selects the int32 sign bit, yielding only zero or one.
	}

	return d.String()
}

func (c Context) validate(ctx context.Context) (gomath.Limits, error) {
	if ctx == nil {
		return gomath.Limits{}, fmt.Errorf("%w: nil context", gomath.ErrInvalidArgument)
	}
	if err := ctx.Err(); err != nil {
		return gomath.Limits{}, err
	}
	limits := c.Limits
	if limits == (gomath.Limits{}) {
		limits = gomath.DefaultLimits()
	}
	if err := limits.Validate(); err != nil {
		return gomath.Limits{}, err
	}
	if c.Precision == 0 || c.Precision > limits.MaxPrecision {
		return gomath.Limits{}, fmt.Errorf("%w: decimal precision", gomath.ErrInvalidArgument)
	}
	if uint64(c.Precision) > uint64(limits.MaxIntermediateBits) { // #nosec G115 -- Limits.Validate has admitted a positive host-int bit budget, which fits uint64.
		return gomath.Limits{}, fmt.Errorf("%w: decimal precision", ErrLimit)
	}
	if !c.Rounding.Valid() {
		return gomath.Limits{}, fmt.Errorf("%w: decimal context", gomath.ErrInvalidArgument)
	}
	if c.MinExponent > c.MaxExponent {
		return gomath.Limits{}, fmt.Errorf("%w: decimal context", gomath.ErrInvalidArgument)
	}
	if exponentMagnitude(c.MinExponent) > uint32(limits.MaxExponentMagnitude) { // #nosec G115 -- Limits.Validate has admitted a positive int32 maximum, which fits uint32.
		return gomath.Limits{}, fmt.Errorf("%w: decimal context", gomath.ErrInvalidArgument)
	}
	if exponentMagnitude(c.MaxExponent) > uint32(limits.MaxExponentMagnitude) { // #nosec G115 -- Limits.Validate has admitted a positive int32 maximum, which fits uint32.
		return gomath.Limits{}, fmt.Errorf("%w: decimal context", gomath.ErrInvalidArgument)
	}

	return limits, nil
}

func (c Context) apply(value Decimal, limits gomath.Limits) (Result, error) {
	conditions := gomath.Condition(0)
	digits := decimalDigits(&value.coefficient)
	if value.Sign() == 0 {
		return c.finish(value, conditions, limits)
	}
	if uint64(digits) <= uint64(c.Precision) { // #nosec G115 -- decimalDigits returns a string length, so its nonnegative host-int result fits uint64.
		return c.finish(value, conditions, limits)
	}
	drop := int64(digits) - int64(c.Precision)
	exponent, err := checkedRoundedExponent(value.exponent, drop, limits.MaxExponentMagnitude)
	if err != nil {
		return Result{}, fmt.Errorf("%w: rounded exponent", ErrLimit)
	}
	coefficient, rounded := roundCoefficient(&value.coefficient, uint32(drop), c.Rounding) // #nosec G115 -- Positive drop passed checkedRoundedExponent; admitted int32 exponent endpoints bound it below 2^32.
	conditions = rounded
	value = fromBig(coefficient, exponent)
	if uint64(decimalDigits(&value.coefficient)) > uint64(c.Precision) { // #nosec G115 -- decimalDigits returns a string length, so its nonnegative host-int result fits uint64.
		exponent, err = checkedExponent(int64(value.exponent)+1, limits.MaxExponentMagnitude)
		if err != nil {
			return Result{}, fmt.Errorf("%w: rounded exponent", ErrLimit)
		}
		value = fromBig(new(big.Int).Quo(&value.coefficient, big.NewInt(10)), exponent)
	}

	return c.finish(value, conditions, limits)
}

func checkedRoundedExponent(exponent int32, drop int64, maximum int32) (int32, error) {
	// Compare before addition: even a caller-authorized host-sized coefficient
	// cannot wrap its derived exponent. An admitted nonnegative drop is at most
	// MaxInt32-MinInt32, so it also fits uint32 before roundCoefficient uses it.
	if drop < 0 || drop > int64(maximum)-int64(exponent) {
		return 0, ErrLimit
	}

	return checkedExponent(int64(exponent)+drop, maximum)
}

func (c Context) finish(value Decimal, conditions gomath.Condition, limits gomath.Limits) (Result, error) {
	if value.Sign() != 0 {
		adjusted := int64(value.exponent) + int64(decimalDigits(&value.coefficient)) - 1
		if adjusted > int64(c.MaxExponent) {
			conditions |= gomath.ConditionOverflow | gomath.ConditionRounded | gomath.ConditionInexact
			exponent, err := checkedExponent(
				int64(c.MaxExponent)-int64(c.Precision)+1,
				limits.MaxExponentMagnitude,
			)
			if err != nil {
				return Result{}, fmt.Errorf("%w: overflow exponent", ErrLimit)
			}
			// The clamped coefficient contains Precision decimal digits. Reject
			// its power-of-ten intermediate before allocating it.
			if 1+estimatedBitGrowth(c.Precision, 3_321_928_095) > uint64(limits.MaxIntermediateBits) { // #nosec G115 -- Context validation admitted a positive host-int bit budget, which fits uint64.
				return Result{}, fmt.Errorf("%w: overflow coefficient", ErrLimit)
			}
			coefficient := new(big.Int).Sub(pow10(c.Precision), big.NewInt(1))
			if value.Sign() == -1 {
				coefficient.Neg(coefficient)
			}
			value = fromBig(coefficient, exponent)
		} else if adjusted < int64(c.MinExponent) {
			conditions = conditions | gomath.ConditionSubnormal
			minimumExponent, err := checkedExponent(
				int64(c.MinExponent)-int64(c.Precision)+1,
				limits.MaxExponentMagnitude,
			)
			if err != nil {
				return Result{}, fmt.Errorf("%w: underflow exponent", ErrLimit)
			}
			if value.exponent < minimumExponent {
				drop := exponentDifference(minimumExponent, value.exponent)
				coefficient, rounded := roundCoefficient(&value.coefficient, drop, c.Rounding)
				conditions |= rounded
				if rounded.Has(gomath.ConditionInexact) {
					conditions |= gomath.ConditionUnderflow
				}
				value = fromBig(coefficient, minimumExponent)
			}
		}
	}
	if outputDigits(&value.coefficient, value.exponent) > limits.MaxOutputDigits {
		return Result{}, fmt.Errorf("%w: decimal output", ErrLimit)
	}
	result := Result{Value: value, Conditions: conditions}
	if trapped := conditions & c.Traps; trapped != 0 {
		return result, fmt.Errorf("%w: %s", gomath.ErrTrappedCondition, trapped)
	}

	return result, nil
}

func exactAdd(ctx context.Context, left, right Decimal, limits gomath.Limits, subtract bool) (Decimal, error) {
	if err := validateWork(ctx, limits); err != nil {
		return Decimal{}, err
	}
	if err := checkDecimalOperands(limits, left, right); err != nil {
		return Decimal{}, err
	}
	difference := exponentDifference(left.exponent, right.exponent)
	if difference > uint32(limits.MaxExponentMagnitude) { // #nosec G115 -- validateWork has admitted a positive int32 maximum, which fits uint32.
		return Decimal{}, fmt.Errorf("%w: exponent alignment", ErrLimit)
	}
	exponent := min(left.exponent, right.exponent)
	l, err := scaleCoefficient(&left.coefficient, uint32(left.exponent-exponent), limits) // #nosec G115 -- exponent is the smaller admitted int32 endpoint; the nonnegative difference passed the alignment budget above.
	if err != nil {
		return Decimal{}, fmt.Errorf("%w: aligned coefficient", err)
	}
	r, err := scaleCoefficient(&right.coefficient, uint32(right.exponent-exponent), limits) // #nosec G115 -- exponent is the smaller admitted int32 endpoint; the nonnegative difference passed the alignment budget above.
	if err != nil {
		return Decimal{}, fmt.Errorf("%w: aligned coefficient", err)
	}
	result := new(big.Int)
	if subtract {
		result.Sub(l, r)
	} else {
		result.Add(l, r)
	}

	return FromBig(result, exponent, limits)
}

func checkDecimalOperands(limits gomath.Limits, values ...Decimal) error {
	for _, value := range values {
		if value.coefficient.BitLen() > limits.MaxIntermediateBits ||
			exponentMagnitude(value.exponent) > uint32(limits.MaxExponentMagnitude) { // #nosec G115 -- All public callers validate a positive int32 exponent maximum before operand admission.
			return fmt.Errorf("%w: decimal operand", ErrLimit)
		}
	}

	return nil
}

func divide(
	numerator Decimal,
	denominator Decimal,
	precision uint32,
	mode RoundingMode,
	limits gomath.Limits,
	preservePrecision bool,
) (Decimal, gomath.Condition, error) {
	n := new(big.Int).Abs(&numerator.coefficient)
	d := new(big.Int).Abs(&denominator.coefficient)
	exponentShift := int64(numerator.exponent) - int64(denominator.exponent)
	adjusted := int64(decimalDigits(n)) - int64(decimalDigits(d)) + exponentShift
	if compareRatioPower10(n, d, adjusted-exponentShift) < 0 {
		adjusted--
	}
	resultExponent := adjusted - int64(precision) + 1
	scale := exponentShift - resultExponent
	switch compareInt64(scale, 0) {
	case 1:
		if scale > int64(limits.MaxExponentMagnitude) {
			return Decimal{}, 0, fmt.Errorf("%w: division scale", ErrLimit)
		}
		var err error
		n, err = scaleCoefficient(n, uint32(scale), limits) // #nosec G115 -- Positive scale was checked against the validated int32 exponent maximum above.
		if err != nil {
			return Decimal{}, 0, err
		}
	case -1:
		if -scale > int64(limits.MaxExponentMagnitude) {
			return Decimal{}, 0, fmt.Errorf("%w: division scale", ErrLimit)
		}
		var err error
		d, err = scaleCoefficient(d, uint32(-scale), limits) // #nosec G115 -- Negative scale's magnitude was checked against the validated int32 exponent maximum above.
		if err != nil {
			return Decimal{}, 0, err
		}
	}
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(n, d, remainder)
	conditions := gomath.Condition(0)
	if remainder.Sign() != 0 {
		conditions = gomath.ConditionRounded | gomath.ConditionInexact
		negative := numerator.Sign() != denominator.Sign()
		sign := 1
		if negative {
			sign = -1
		}
		if shouldIncrement(quotient, remainder, d, sign, mode) {
			quotient.Add(quotient, big.NewInt(1))
		}
		if decimalDigits(quotient) > int(precision) {
			quotient.Quo(quotient, big.NewInt(10))
			resultExponent++
		}
	} else if !preservePrecision {
		resultExponent += int64(removeFactor(quotient, 10))
	} else {
		conditions = gomath.ConditionRounded
	}
	if numerator.Sign() != denominator.Sign() {
		quotient.Neg(quotient)
	}
	exponent, err := checkedExponent(resultExponent, limits.MaxExponentMagnitude)
	if err != nil {
		return Decimal{}, 0, fmt.Errorf("%w: quotient exponent", ErrLimit)
	}

	return fromBig(quotient, exponent), conditions, nil
}

func scaleCoefficient(coefficient *big.Int, shift uint32, limits gomath.Limits) (*big.Int, error) {
	if coefficient.Sign() == 0 {
		return new(big.Int).Set(coefficient), nil
	}
	if shift == 0 {
		return new(big.Int).Set(coefficient), nil
	}
	growth := estimatedBitGrowth(shift, 3_321_928_094)
	if uint64(coefficient.BitLen())+growth > uint64(limits.MaxIntermediateBits) { // #nosec G115 -- BitLen is nonnegative; all public callers validate a positive host-int bit budget, both fitting uint64.
		return nil, fmt.Errorf("%w: scaled coefficient", ErrLimit)
	}
	result := new(big.Int).Mul(coefficient, pow10(shift))
	if result.BitLen() > limits.MaxIntermediateBits {
		return nil, fmt.Errorf("%w: scaled coefficient", ErrLimit)
	}

	return result, nil
}

func multiplyPowerLimited(coefficient *big.Int, base int64, exponent uint32, limits gomath.Limits) (*big.Int, error) {
	growthPerBillion := uint64(1_000_000_000)
	if base == 5 {
		growthPerBillion = 2_321_928_094
	}
	growth := estimatedBitGrowth(exponent, growthPerBillion)
	if uint64(coefficient.BitLen())+growth > uint64(limits.MaxIntermediateBits) { // #nosec G115 -- BitLen is nonnegative; QuoExact validates a positive host-int bit budget, both fitting uint64.
		return nil, fmt.Errorf("%w: quotient coefficient", ErrLimit)
	}
	power := new(big.Int).Exp(big.NewInt(base), new(big.Int).SetUint64(uint64(exponent)), nil)
	result := new(big.Int).Mul(coefficient, power)
	if result.BitLen() > limits.MaxIntermediateBits {
		return nil, fmt.Errorf("%w: quotient coefficient", ErrLimit)
	}

	return result, nil
}

func roundCoefficient(coefficient *big.Int, drop uint32, mode RoundingMode) (*big.Int, gomath.Condition) {
	// A divisor with more decimal places than the coefficient has digits
	// leaves a quotient of zero and a remainder strictly below half. Decide
	// rounding directly rather than allocating an input-exponent-sized power.
	if uint64(drop) > uint64(decimalDigits(coefficient)) { // #nosec G115 -- decimalDigits returns a nonnegative string length, which fits uint64.
		result := new(big.Int)
		conditions := gomath.ConditionRounded
		if sign := coefficient.Sign(); sign != 0 {
			conditions |= gomath.ConditionInexact
			switch mode {
			case Up:
				result.SetInt64(int64(sign))
			case Ceiling:
				result.SetInt64(int64(max(sign, 0)))
			case Floor:
				result.SetInt64(int64(min(sign, 0)))
			case gomath.RoundHalfEven, gomath.RoundHalfUp, gomath.RoundHalfDown, gomath.RoundDown:
				// Other values need no handling here.
			}
		}
		return result, conditions
	}
	divisor := pow10(drop)
	abs := new(big.Int).Abs(coefficient)
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(abs, divisor, remainder)
	conditions := gomath.ConditionRounded
	if remainder.Sign() != 0 {
		conditions |= gomath.ConditionInexact
		if shouldIncrement(quotient, remainder, divisor, coefficient.Sign(), mode) {
			quotient.Add(quotient, big.NewInt(1))
		}
	}
	if coefficient.Sign() == -1 {
		quotient.Neg(quotient)
	}

	return quotient, conditions
}

func shouldIncrement(quotient, remainder, divisor *big.Int, sign int, mode RoundingMode) bool {
	switch mode {
	case Down:
		return false
	case Up:
		return true
	case Ceiling:
		return sign > 0
	case Floor:
		return sign < 0
	case gomath.RoundHalfEven, gomath.RoundHalfUp, gomath.RoundHalfDown:
		// Other values need no handling here.
	}
	comparison := new(big.Int).Lsh(new(big.Int).Set(remainder), 1).Cmp(divisor)
	if comparison > 0 {
		return true
	}
	if comparison < 0 {
		return false
	}
	if mode == HalfUp {
		return true
	}
	if mode == HalfDown {
		return false
	}

	return quotient.Bit(0) == 1
}

func validateWork(ctx context.Context, limits gomath.Limits) error {
	if ctx == nil {
		return fmt.Errorf("%w: nil context", gomath.ErrInvalidArgument)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	return limits.Validate()
}

func fromBig(coefficient *big.Int, exponent int32) Decimal {
	var result Decimal
	result.coefficient.Set(coefficient)
	result.exponent = exponent

	return result
}

func align(left, right Decimal) (*big.Int, *big.Int, int32) {
	exponent := min(left.exponent, right.exponent)
	l := new(big.Int).Mul(&left.coefficient, pow10(exponentDifference(left.exponent, exponent)))
	r := new(big.Int).Mul(&right.coefficient, pow10(exponentDifference(right.exponent, exponent)))

	return l, r, exponent
}

func pow10(exponent uint32) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), new(big.Int).SetUint64(uint64(exponent)), nil)
}

func removeFactor(value *big.Int, factor int64) uint32 {
	count := uint32(0)
	divisor := big.NewInt(factor)
	for {
		quotient, remainder := new(big.Int), new(big.Int)
		quotient.QuoRem(value, divisor, remainder)
		if remainder.Sign() != 0 {
			return count
		}
		value.Set(quotient)
		count++
	}
}

func scanParsedDecimal(input string, options ParseOptions) (string, int, int32, error) {
	hasIntegerDigits := false
	fractionCount := 0
	totalDigits := 0
	hasFraction := false
	previousUnderscore := false
	leadingZero := false
	exponentStart := -1
	for index := 0; index < len(input); index++ {
		character := input[index]
		if character == 'e' || character == 'E' {
			if !options.AllowExponent || previousUnderscore ||
				!validMantissa(hasIntegerDigits, hasFraction, fractionCount, options.AllowBarePoint) {
				return "", 0, 0, ErrInvalid
			}
			exponentStart = index + 1
			break
		}
		if character == '.' {
			if hasFraction || previousUnderscore || (!hasIntegerDigits && !options.AllowBarePoint) {
				return "", 0, 0, ErrInvalid
			}
			hasFraction = true
			continue
		}
		if character == '_' {
			componentHasDigits := hasIntegerDigits
			if hasFraction {
				componentHasDigits = fractionCount > 0
			}
			if !options.AllowUnderscores || previousUnderscore || !componentHasDigits {
				return "", 0, 0, ErrInvalid
			}
			previousUnderscore = true
			continue
		}
		if character < '0' || character > '9' {
			return "", 0, 0, ErrInvalid
		}
		if !hasFraction {
			if leadingZero && !options.AllowLeadingZeros {
				return "", 0, 0, ErrInvalid
			}
			if !hasIntegerDigits {
				leadingZero = character == '0'
			}
			hasIntegerDigits = true
		} else {
			fractionCount++
		}
		if totalDigits >= options.Limits.MaxInputDigits {
			return "", 0, 0, fmt.Errorf("%w: decimal input digits", ErrLimit)
		}
		totalDigits++
		previousUnderscore = false
	}
	if previousUnderscore || !validMantissa(hasIntegerDigits, hasFraction, fractionCount, options.AllowBarePoint) {
		return "", 0, 0, ErrInvalid
	}
	mantissaEnd := len(input)
	if exponentStart != -1 {
		mantissaEnd = exponentStart - 1
	}
	var digits strings.Builder
	digits.Grow(totalDigits)
	for index := 0; index < mantissaEnd; index++ {
		character := input[index]
		if character >= '0' && character <= '9' {
			digits.WriteByte(character)
		}
	}
	if exponentStart == -1 {
		return digits.String(), fractionCount, 0, nil
	}
	exponent, err := scanDecimalExponent(input[exponentStart:], options.Limits.MaxExponentMagnitude)
	if err != nil {
		return "", 0, 0, err
	}

	return digits.String(), fractionCount, exponent, nil
}

// validMantissa requires digits on both sides of a point unless bare points are
// enabled, in which case one side suffices but the mantissa still needs a digit.
func validMantissa(hasIntegerDigits, hasFraction bool, fractionCount int, allowBarePoint bool) bool {
	if allowBarePoint {
		return hasIntegerDigits || fractionCount > 0
	}

	return hasIntegerDigits && (!hasFraction || fractionCount > 0)
}

func scanDecimalExponent(input string, maximum int32) (int32, error) {
	if input == "" {
		return 0, ErrInvalid
	}
	tokenBytes := 0
	index := 0
	if input[0] == '+' || input[0] == '-' {
		tokenBytes++
		index++
	}
	if index == len(input) {
		return 0, ErrInvalid
	}
	for ; index < len(input); index++ {
		if tokenBytes >= 11 {
			return 0, fmt.Errorf("%w: decimal exponent", ErrLimit)
		}
		character := input[index]
		if character < '0' || character > '9' {
			return 0, ErrInvalid
		}
		tokenBytes++
	}
	exponent, err := strconv.ParseInt(input, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%w: decimal exponent", ErrLimit)
	}

	return checkedExponent(exponent, maximum)
}

func saturatedTwicePlus(value, overhead int) int {
	maximum := int(^uint(0) >> 1)
	if value > (maximum-overhead)/2 {
		return maximum
	}

	return 2*value + overhead
}

func decimalDigits(value *big.Int) int { return len(new(big.Int).Abs(value).String()) }

func outputDigits(coefficient *big.Int, exponent int32) int {
	digits := decimalDigits(coefficient)
	if exponent == 0 {
		return digits
	}
	magnitude := exponentMagnitude(exponent)
	if uint32(exponent)>>31 == 0 { // #nosec G115 -- Two's-complement conversion intentionally exposes the int32 sign bit.
		return digits + int(magnitude)
	}
	if int64(magnitude) >= int64(digits) {
		return int(magnitude) + 1
	}

	return digits
}

func exponentMagnitude(exponent int32) uint32 {
	return uint32(integerMagnitude(int64(exponent))) // #nosec G115 -- Any int32 exponent has magnitude at most 2^31, which fits uint32.
}

func exponentDifference(left, right int32) uint32 {
	difference := int64(left) - int64(right)

	return uint32(integerMagnitude(difference)) // #nosec G115 -- The difference of two int32 exponents has magnitude at most 2^32-1, which fits uint32.
}

func integerMagnitude(value int64) uint64 {
	mask := uint64(value >> 63) // #nosec G115 -- Arithmetic sign extension intentionally becomes an all-zero or all-one unsigned mask.

	return (uint64(value) ^ mask) - mask // #nosec G115 -- Two's-complement unsigned arithmetic computes the full int64 magnitude, including MinInt64.
}

func estimatedBitGrowth(exponent uint32, bitsPerBillion uint64) uint64 {
	return uint64(exponent) * bitsPerBillion / 1_000_000_000
}

func checkedExponent(exponent int64, maximum int32) (int32, error) {
	if exponent < -int64(maximum) {
		return 0, fmt.Errorf("%w: decimal exponent", ErrLimit)
	}
	if exponent > int64(maximum) {
		return 0, fmt.Errorf("%w: decimal exponent", ErrLimit)
	}

	return int32(exponent), nil // #nosec G115 -- Both signed bounds were checked against the int32 maximum above.
}

func compareRatioPower10(numerator, denominator *big.Int, exponent int64) int {
	sign := numerator.Sign()
	if sign != denominator.Sign() {
		return compareInts(sign, denominator.Sign())
	}
	if sign == 0 {
		return 0
	}
	left := strings.TrimPrefix(numerator.String(), "-")
	right := strings.TrimPrefix(denominator.String(), "-")
	leftLength, rightLength := uint64(len(left)), uint64(len(right))
	// A string length is at most MaxInt64, and the exponent magnitude is
	// at most 1<<63, so their sum fits uint64 even for MinInt64.
	if exponent >= 0 {
		rightLength += integerMagnitude(exponent)
	} else {
		leftLength += integerMagnitude(exponent)
	}
	if leftLength < rightLength {
		return -sign
	}
	if leftLength > rightLength {
		return sign
	}
	// Equal-length magnitudes can be compared with virtual trailing zeros.
	// Once the actual digits end on both sides, the remaining zeros match;
	// neither a power of ten nor exponent-sized padding is allocated. The
	// comparison work is bounded by the larger actual digit count.
	digitCount := max(len(left), len(right))
	for index := 0; index < digitCount; index++ {
		leftDigit, rightDigit := byte('0'), byte('0')
		if index < len(left) {
			leftDigit = left[index]
		}
		if index < len(right) {
			rightDigit = right[index]
		}
		if leftDigit < rightDigit {
			return -sign
		}
		if leftDigit > rightDigit {
			return sign
		}
	}

	return 0
}

func compareInts(left, right int) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}

	return 0
}

func compareInt64(left, right int64) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}

	return 0
}
