// Package integer provides immutable arbitrary-precision signed integers.
// Constructors and Big copy mutable storage; copying an Integer and concurrent
// read/value operations do not mutate shared operands. The zero value is zero.
//
// Arithmetic taking a context checks nil/cancellation, limits and operand bit
// lengths before work or zero/identity shortcuts. Synchronous math/big
// primitives are not preemptible; higher-degree roots and random rejection
// loops add checkpoints. Methods without a limits argument do not impose a
// fresh budget.
package integer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"strings"

	gomath "github.com/faustbrian/go-math"
)

// Integer is an immutable arbitrary-precision signed integer. Its zero value
// represents zero.
type Integer struct{ n big.Int }

// ParseOptions controls the integer grammar and mandatory resource bounds. The
// zero options value is invalid; signs are accepted unless RejectSign is set.
type ParseOptions struct {
	// Base is required and must be in [2, 36]; alphabetic digits are
	// case-insensitive.
	Base int
	// AllowUnderscores admits separators only between valid digits.
	AllowUnderscores bool
	// AllowLeadingZeros admits multiple leading zeros; otherwise only a single
	// zero is valid.
	AllowLeadingZeros bool
	// AllowWhitespace trims surrounding Unicode whitespace after raw-byte
	// admission.
	AllowWhitespace bool
	// RejectSign rejects both leading + and - signs when true.
	RejectSign bool
	// Limits must pass Validate; an all-zero value does not select defaults.
	Limits gomath.Limits
}

// Zero returns the canonical integer zero.
func Zero() Integer { return Integer{} }

// New constructs an Integer from a signed machine integer.
func New(value int64) Integer {
	var result Integer
	result.n.SetInt64(value)

	return result
}

// NewUnsigned constructs an Integer from an unsigned machine integer.
func NewUnsigned(value uint64) Integer {
	var result Integer
	result.n.SetUint64(value)

	return result
}

// FromBig copies a non-nil value after validating limits and
// MaxIntermediateBits. It does not impose the textual input or output digit
// ceilings.
func FromBig(value *big.Int, limits gomath.Limits) (Integer, error) {
	if value == nil {
		return Integer{}, fmt.Errorf("%w: nil big.Int", gomath.ErrInvalidArgument)
	}
	if err := validateLimits(limits); err != nil {
		return Integer{}, err
	}
	if err := checkBits(value.BitLen(), limits); err != nil {
		return Integer{}, err
	}

	return fromBig(value), nil
}

// Parse parses a signed integer in the explicit base; no prefix or base
// inference is performed. The optional whitespace policy trims only the ends.
//
// Before trimming, the raw byte ceiling is saturating 2*MaxInputDigits+64.
// Within it, parsing stops at the first conclusive syntax or digit-limit
// failure. Malformed grammar wraps ErrInvalidSyntax; crossed digit/bit bounds
// wrap ErrLimitExceeded. Diagnostics do not include the input.
func Parse(text string, options ParseOptions) (Integer, error) {
	if err := validateLimits(options.Limits); err != nil {
		return Integer{}, err
	}
	if options.Base < 2 || options.Base > 36 {
		return Integer{}, fmt.Errorf("%w: base must be between 2 and 36", gomath.ErrInvalidArgument)
	}
	if len(text) > saturatedTwicePlus(options.Limits.MaxInputDigits, 64) {
		return Integer{}, fmt.Errorf("%w: integer input bytes", gomath.ErrLimitExceeded)
	}
	if text == "" {
		return Integer{}, gomath.ErrInvalidSyntax
	}
	if options.AllowWhitespace {
		text = strings.TrimSpace(text)
	} else if strings.TrimSpace(text) != text {
		return Integer{}, gomath.ErrInvalidSyntax
	}
	if text == "" {
		return Integer{}, gomath.ErrInvalidSyntax
	}

	digits := text
	if digits[0] == '+' || digits[0] == '-' {
		if options.RejectSign || len(digits) == 1 {
			return Integer{}, gomath.ErrInvalidSyntax
		}
		digits = digits[1:]
	}
	clean, _, err := validateDigitsLimited(
		digits, options.Base, options.AllowUnderscores, options.AllowLeadingZeros,
		options.Limits.MaxInputDigits,
	)
	if err != nil {
		return Integer{}, err
	}
	if text[0] == '-' {
		clean = "-" + clean
	}
	value, _ := new(big.Int).SetString(clean, options.Base)
	if err := checkBits(value.BitLen(), options.Limits); err != nil {
		return Integer{}, err
	}

	return fromBig(value), nil
}

// Big returns a mutable copy of the value.
func (i Integer) Big() *big.Int { return new(big.Int).Set(&i.n) }

// String returns the canonical base-10 representation.
func (i Integer) String() string { return i.n.String() }

// MarshalText returns the canonical base-10 representation.
func (i Integer) MarshalText() ([]byte, error) { return []byte(i.String()), nil }

// MarshalJSON encodes the integer as a JSON string to prevent precision loss.
func (i Integer) MarshalJSON() ([]byte, error) { return json.Marshal(i.String()) }

// Sign returns -1, 0, or +1.
func (i Integer) Sign() int { return i.n.Sign() }

// Cmp compares i and other numerically.
func (i Integer) Cmp(other Integer) int { return i.n.Cmp(&other.n) }

// Equal reports numeric equality.
func (i Integer) Equal(other Integer) bool { return i.Cmp(other) == 0 }

// Neg returns -i.
func (i Integer) Neg() Integer { return fromBig(new(big.Int).Neg(&i.n)) }

// Abs returns the absolute value of i.
func (i Integer) Abs() Integer { return fromBig(new(big.Int).Abs(&i.n)) }

// Add returns i + other.
func (i Integer) Add(ctx context.Context, other Integer, limits gomath.Limits) (Integer, error) {
	return binary(ctx, &i.n, &other.n, limits, (*big.Int).Add)
}

// Sub returns i - other.
func (i Integer) Sub(ctx context.Context, other Integer, limits gomath.Limits) (Integer, error) {
	return binary(ctx, &i.n, &other.n, limits, (*big.Int).Sub)
}

// Mul returns i * other.
func (i Integer) Mul(ctx context.Context, other Integer, limits gomath.Limits) (Integer, error) {
	if err := validateContext(ctx, limits); err != nil {
		return Integer{}, err
	}
	if err := checkIntegerOperands(limits, &i.n, &other.n); err != nil {
		return Integer{}, err
	}
	if i.n.BitLen()+other.n.BitLen() > limits.MaxIntermediateBits+1 {
		return Integer{}, fmt.Errorf("%w: multiplication", gomath.ErrLimitExceeded)
	}

	return checked(new(big.Int).Mul(&i.n, &other.n), limits)
}

// Quo returns the quotient truncated toward zero under explicit resource
// bounds. A zero divisor returns ErrDivisionByZero after operand admission.
func (i Integer) Quo(ctx context.Context, divisor Integer, limits gomath.Limits) (Integer, error) {
	quotient, _, err := i.QuoRem(ctx, divisor, limits)

	return quotient, err
}

// QuoRem returns a quotient truncated toward zero and a remainder with i's sign
// (or zero). It satisfies i = quotient*divisor + remainder and
// |remainder| < |divisor|. A zero divisor returns ErrDivisionByZero after
// operand admission; failure returns zero for both results.
func (i Integer) QuoRem(ctx context.Context, divisor Integer, limits gomath.Limits) (Integer, Integer, error) {
	if err := validateContext(ctx, limits); err != nil {
		return Integer{}, Integer{}, err
	}
	if err := checkIntegerOperands(limits, &i.n, &divisor.n); err != nil {
		return Integer{}, Integer{}, err
	}
	if divisor.Sign() == 0 {
		return Integer{}, Integer{}, gomath.ErrDivisionByZero
	}
	quotient := new(big.Int)
	remainder := new(big.Int)
	quotient.QuoRem(&i.n, &divisor.n, remainder)

	return fromBig(quotient), fromBig(remainder), nil
}

// Mod returns the Euclidean modulus in [0, modulus). Modulus must be positive
// and work is performed under explicit resource bounds. Zero returns
// ErrDivisionByZero; a negative modulus returns ErrDomain.
func (i Integer) Mod(ctx context.Context, modulus Integer, limits gomath.Limits) (Integer, error) {
	if err := validateContext(ctx, limits); err != nil {
		return Integer{}, err
	}
	if err := checkIntegerOperands(limits, &i.n, &modulus.n); err != nil {
		return Integer{}, err
	}
	if modulus.Sign() <= 0 {
		if modulus.Sign() == 0 {
			return Integer{}, gomath.ErrDivisionByZero
		}
		return Integer{}, fmt.Errorf("%w: modulus must be positive", gomath.ErrDomain)
	}

	return fromBig(new(big.Int).Mod(&i.n, &modulus.n)), nil
}

// Pow returns i raised to a nonnegative exponent, including 0^0 = 1. Exponent
// and operand budgets are checked even for an exponent of zero.
func (i Integer) Pow(ctx context.Context, exponent uint64, limits gomath.Limits) (Integer, error) {
	if err := validateContext(ctx, limits); err != nil {
		return Integer{}, err
	}
	if err := checkIntegerOperands(limits, &i.n); err != nil {
		return Integer{}, err
	}
	if exponent > limits.MaxPowerExponent {
		return Integer{}, fmt.Errorf("%w: power exponent", gomath.ErrLimitExceeded)
	}
	if exponent != 0 && uint64(i.n.BitLen()) > uint64(limits.MaxIntermediateBits)/exponent+1 { // #nosec G115 -- BitLen is nonnegative; validateContext admits a positive host-int bit budget, both fitting uint64.
		return Integer{}, fmt.Errorf("%w: power result", gomath.ErrLimitExceeded)
	}
	result := new(big.Int).Exp(&i.n, new(big.Int).SetUint64(exponent), nil)

	return checked(result, limits)
}

// Root returns the integral nth root truncated toward zero. A zero degree or an
// even root of a negative value returns ErrDomain. Higher-degree search checks
// ctx between candidates; the square-root primitive cannot be interrupted
// mid-call.
func (i Integer) Root(ctx context.Context, degree uint32, limits gomath.Limits) (Integer, error) {
	if err := validateContext(ctx, limits); err != nil {
		return Integer{}, err
	}
	if err := checkIntegerOperands(limits, &i.n); err != nil {
		return Integer{}, err
	}
	if degree == 0 {
		return Integer{}, fmt.Errorf("%w: root degree is zero", gomath.ErrDomain)
	}
	if degree > limits.MaxRootDegree {
		return Integer{}, fmt.Errorf("%w: root degree", gomath.ErrLimitExceeded)
	}
	negative := i.Sign() == -1
	if negative && degree%2 == 0 {
		return Integer{}, fmt.Errorf("%w: even root of a negative integer", gomath.ErrDomain)
	}
	abs := new(big.Int).Abs(&i.n)
	if abs.Sign() == 0 {
		return i, nil
	}
	if degree == 1 {
		return i, nil
	}
	if degree == 2 {
		result := new(big.Int).Sqrt(abs)
		return fromBig(result), nil
	}
	root, err := nthRoot(ctx, abs, degree)
	if err != nil {
		return Integer{}, err
	}
	if negative {
		root.Neg(root)
	}

	return fromBig(root), nil
}

// Min returns the lesser operand.
func Min(left, right Integer) Integer {
	switch left.Cmp(right) {
	case -1, 0:
		return left
	default:
		return right
	}
}

// Max returns the greater operand.
func Max(left, right Integer) Integer {
	switch left.Cmp(right) {
	case 0, 1:
		return left
	default:
		return right
	}
}

// Clamp restricts value to the inclusive interval [minimum, maximum].
// An inverted interval returns ErrInvalidArgument.
func Clamp(value, minimum, maximum Integer) (Integer, error) {
	if minimum.Cmp(maximum) > 0 {
		return Integer{}, fmt.Errorf("%w: inverted clamp interval", gomath.ErrInvalidArgument)
	}

	return Max(minimum, Min(value, maximum)), nil
}

// GCD returns the nonnegative greatest common divisor.
func GCD(ctx context.Context, left, right Integer, limits gomath.Limits) (Integer, error) {
	if err := validateContext(ctx, limits); err != nil {
		return Integer{}, err
	}
	if err := checkIntegerOperands(limits, &left.n, &right.n); err != nil {
		return Integer{}, err
	}

	return checked(new(big.Int).GCD(nil, nil, &left.n, &right.n), limits)
}

// LCM returns the nonnegative least common multiple.
func LCM(ctx context.Context, left, right Integer, limits gomath.Limits) (Integer, error) {
	if err := validateContext(ctx, limits); err != nil {
		return Integer{}, err
	}
	if err := checkIntegerOperands(limits, &left.n, &right.n); err != nil {
		return Integer{}, err
	}
	if left.Sign() == 0 {
		return Integer{}, nil
	}
	if right.Sign() == 0 {
		return Integer{}, nil
	}
	gcd := new(big.Int).GCD(nil, nil, &left.n, &right.n)
	result := new(big.Int).Quo(new(big.Int).Abs(&left.n), gcd)
	if result.BitLen()+right.n.BitLen() > limits.MaxIntermediateBits+1 {
		return Integer{}, fmt.Errorf("%w: least common multiple", gomath.ErrLimitExceeded)
	}
	result.Mul(result, new(big.Int).Abs(&right.n))

	return checked(result, limits)
}

// Random samples from [minimum, maximum) using bounded rejection sampling and
// the caller's reader. The interval must be nonempty and source non-nil.
// Uniform output requires uniform source bytes; choose the source's security
// policy explicitly.
//
// Cancellation is checked before each sampling attempt, not inside io.ReadFull
// or a blocking Read call. Exhausting MaxRandomAttempts returns
// ErrLimitExceeded. A reader failure wraps ErrRandomSource and preserves the
// exact caller cause for errors.Is/errors.As; the outer message never formats
// that cause.
func Random(ctx context.Context, source io.Reader, minimum, maximum Integer, limits gomath.Limits) (Integer, error) {
	// validateContext also rejects nil; repeating the check here lets nil
	// analysis see that the sampling loop never calls a nil ctx.
	if ctx == nil {
		return Integer{}, fmt.Errorf("%w: nil context", gomath.ErrInvalidArgument)
	}
	if err := validateContext(ctx, limits); err != nil {
		return Integer{}, err
	}
	if err := checkIntegerOperands(limits, &minimum.n, &maximum.n); err != nil {
		return Integer{}, err
	}
	if source == nil {
		return Integer{}, fmt.Errorf("%w: nil random source", gomath.ErrInvalidArgument)
	}
	rangeSize := new(big.Int).Sub(&maximum.n, &minimum.n)
	if rangeSize.Sign() <= 0 {
		return Integer{}, fmt.Errorf("%w: empty random interval", gomath.ErrInvalidArgument)
	}
	if rangeSize.BitLen() > limits.MaxRandomBits {
		return Integer{}, fmt.Errorf("%w: random range", gomath.ErrLimitExceeded)
	}
	byteCount := (rangeSize.BitLen() + 7) / 8
	space := new(big.Int).Lsh(big.NewInt(1), uint(byteCount*8))
	cutoff := new(big.Int).Sub(space, new(big.Int).Mod(space, rangeSize))
	buffer := make([]byte, byteCount)
	for range limits.MaxRandomAttempts {
		if err := ctx.Err(); err != nil {
			return Integer{}, err
		}
		if _, err := io.ReadFull(source, buffer); err != nil {
			return Integer{}, &randomSourceError{cause: err}
		}
		candidate := new(big.Int).SetBytes(buffer)
		if candidate.Cmp(cutoff) < 0 {
			candidate.Mod(candidate, rangeSize).Add(candidate, &minimum.n)

			return fromBig(candidate), nil
		}
	}

	return Integer{}, fmt.Errorf("%w: random rejection attempts", gomath.ErrLimitExceeded)
}

type randomSourceError struct{ cause error }

// Error returns the fixed random-source category without formatting the caller
// cause.
func (*randomSourceError) Error() string { return gomath.ErrRandomSource.Error() }

// Unwrap returns a fresh slice containing ErrRandomSource and the caller cause.
// Cause traversal preserves identity, not a redaction guarantee for the cause.
func (e *randomSourceError) Unwrap() []error {
	return []error{gomath.ErrRandomSource, e.cause}
}

// Int64 returns an exact signed machine integer or ErrConversion.
func (i Integer) Int64() (int64, error) {
	if !i.n.IsInt64() {
		return 0, gomath.ErrConversion
	}

	return i.n.Int64(), nil
}

// Uint64 returns an exact unsigned machine integer or ErrConversion.
func (i Integer) Uint64() (uint64, error) {
	if !i.n.IsUint64() {
		return 0, gomath.ErrConversion
	}

	return i.n.Uint64(), nil
}

func fromBig(value *big.Int) Integer {
	var result Integer
	result.n.Set(value)

	return result
}

func binary(ctx context.Context, left, right *big.Int, limits gomath.Limits, operation func(*big.Int, *big.Int, *big.Int) *big.Int) (Integer, error) {
	if err := validateContext(ctx, limits); err != nil {
		return Integer{}, err
	}
	if err := checkIntegerOperands(limits, left, right); err != nil {
		return Integer{}, err
	}

	return checked(operation(new(big.Int), left, right), limits)
}

func checked(value *big.Int, limits gomath.Limits) (Integer, error) {
	if err := checkBits(value.BitLen(), limits); err != nil {
		return Integer{}, err
	}

	return fromBig(value), nil
}

func checkBits(bits int, limits gomath.Limits) error {
	if bits > limits.MaxIntermediateBits {
		return fmt.Errorf("%w: integer magnitude", gomath.ErrLimitExceeded)
	}

	return nil
}

func checkIntegerOperands(limits gomath.Limits, values ...*big.Int) error {
	for _, value := range values {
		if err := checkBits(value.BitLen(), limits); err != nil {
			return err
		}
	}

	return nil
}

func validateLimits(limits gomath.Limits) error { return limits.Validate() }

func validateContext(ctx context.Context, limits gomath.Limits) error {
	if ctx == nil {
		return fmt.Errorf("%w: nil context", gomath.ErrInvalidArgument)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	return validateLimits(limits)
}

func validateDigits(text string, base int, allowUnderscores bool) (string, int, bool) {
	clean, count, err := validateDigitsLimited(
		text, base, allowUnderscores, true, int(^uint(0)>>1),
	)

	return clean, count, err == nil
}

func validateDigitsLimited(
	text string,
	base int,
	allowUnderscores bool,
	allowLeadingZeros bool,
	maximum int,
) (string, int, error) {
	count := 0
	hasUnderscore := false
	previousUnderscore := false
	leadingZero := false
	for index := 0; index < len(text); index++ {
		character := text[index]
		if character == '_' {
			if !allowUnderscores {
				return "", 0, gomath.ErrInvalidSyntax
			}
			if count == 0 {
				return "", 0, gomath.ErrInvalidSyntax
			}
			if previousUnderscore {
				return "", 0, gomath.ErrInvalidSyntax
			}
			if index == len(text)-1 {
				return "", 0, gomath.ErrInvalidSyntax
			}
			hasUnderscore = true
			previousUnderscore = true
			continue
		}
		value := digitValue(character)
		if value < 0 || value >= base {
			return "", 0, gomath.ErrInvalidSyntax
		}
		if leadingZero && !allowLeadingZeros {
			return "", 0, gomath.ErrInvalidSyntax
		}
		if count >= maximum {
			return "", 0, fmt.Errorf("%w: input digits", gomath.ErrLimitExceeded)
		}
		if count == 0 {
			leadingZero = character == '0'
		}
		count++
		previousUnderscore = false
	}

	if count == 0 {
		return "", 0, gomath.ErrInvalidSyntax
	}

	if !hasUnderscore {
		return text, count, nil
	}

	return strings.ReplaceAll(text, "_", ""), count, nil
}

func saturatedTwicePlus(value, overhead int) int {
	maximum := int(^uint(0) >> 1)
	if value > (maximum-overhead)/2 {
		return maximum
	}

	return 2*value + overhead
}

func digitValue(character byte) int {
	if character >= '0' && character <= '9' {
		return int(character - '0')
	}
	if character >= 'a' && character <= 'z' {
		return int(character-'a') + 10
	}
	if character >= 'A' && character <= 'Z' {
		return int(character-'A') + 10
	}

	return -1
}

func nthRoot(ctx context.Context, value *big.Int, degree uint32) (*big.Int, error) {
	low := new(big.Int)
	high := new(big.Int).Lsh(big.NewInt(1), uint(rootUpperBoundShift(value.BitLen(), degree)))
	one := big.NewInt(1)
	for new(big.Int).Sub(high, low).Cmp(one) != 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		mid := new(big.Int).Rsh(new(big.Int).Add(low, high), 1)
		if powerAtMost(mid, degree, value) {
			low = mid
		} else {
			high = mid
		}
	}

	return low, nil
}

// nthRoot passes a positive candidate and a positive budgeted radicand.
// Division admits each multiplication only when its product fits the radicand.
func powerAtMost(base *big.Int, exponent uint32, maximum *big.Int) bool {
	if base.Cmp(big.NewInt(1)) == 0 {
		return true
	}
	result := big.NewInt(1)
	factor := new(big.Int).Set(base)
	quotient := new(big.Int)
	maximumBits := maximum.BitLen()
	for exponent != 0 {
		if exponent&1 == 1 {
			combinedBits := result.BitLen() + factor.BitLen()
			if combinedBits-1 > maximumBits {
				return false
			}
			if combinedBits > maximumBits && result.Cmp(quotient.Quo(maximum, factor)) > 0 {
				return false
			}
			result.Mul(result, factor)
			if result.Cmp(maximum) > 0 {
				return false
			}
		}
		exponent = exponent >> 1
		if exponent != 0 {
			combinedBits := factor.BitLen() * 2
			if combinedBits-1 > maximumBits {
				return false
			}
			if combinedBits > maximumBits && factor.Cmp(quotient.Quo(maximum, factor)) > 0 {
				return false
			}
			factor.Mul(factor, factor)
			if factor.Cmp(maximum) > 0 {
				return false
			}
		}
	}

	return true
}

func rootUpperBoundShift(bitLength int, degree uint32) int {
	return int(uint64(bitLength-1)/uint64(degree)) + 2 // #nosec G115 -- Root handles zero and degrees 0/1/2; positive BitLen and degree >= 3 bound the quotient plus two within host int.
}
