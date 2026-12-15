// Package encoding provides optional deterministic version-1 codecs for math
// values. These are package-owned GM frames, not standard interchange formats.
// Integer/rational frames encode normalized values; decimal retains coefficient
// and exponent; Float retains precision, rounding and signed zero.
//
// Decoders first validate Limits and admit at most MaxIntermediateBits/8+64
// input bytes, then require the expected header/type, complete payload and
// canonical representation. Malformed frames return input-free
// ErrInvalidSyntax; constructor resource or argument errors remain classified.
// Decoders borrow input only for the synchronous call; callers must not mutate
// it during decoding. Encoders return independent buffers but have no
// caller-configurable work budget.
package encoding

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/big"

	gomath "github.com/faustbrian/go-math"
	"github.com/faustbrian/go-math/bigfloat"
	"github.com/faustbrian/go-math/decimal"
	"github.com/faustbrian/go-math/integer"
	"github.com/faustbrian/go-math/rational"
)

const (
	version      byte = 1
	kindInteger  byte = 1
	kindRational byte = 2
	kindDecimal  byte = 3
	kindFloat    byte = 4
)

const magic = "GM"

// MarshalInteger returns a new version-1 deterministic signed-magnitude frame.
// It has no limits argument and allocates for the already constructed value.
func MarshalInteger(value integer.Integer) ([]byte, error) {
	result := header(kindInteger)

	return appendSigned(result, value.Big()), nil
}

// UnmarshalInteger decodes a canonical version-1 integer under explicit limits.
// The returned value retains no input buffer; failure returns the zero value.
func UnmarshalInteger(data []byte, limits gomath.Limits) (integer.Integer, error) {
	reader, err := newReader(data, kindInteger, limits)
	if err != nil {
		return integer.Integer{}, err
	}
	value, err := reader.signed()
	if err != nil {
		return integer.Integer{}, invalidEncoding(err)
	}
	if !reader.done() {
		return integer.Integer{}, invalidEncoding(err)
	}

	result, err := integer.FromBig(value, limits)
	if err != nil {
		return integer.Integer{}, err
	}
	// Structural varint decoding accepts overlong lengths; re-encoding enforces
	// the single canonical wire form, not merely equal numeric values.
	encoded, err := MarshalInteger(result)
	if err != nil || !bytes.Equal(data, encoded) {
		return integer.Integer{}, invalidEncoding(err)
	}

	return result, nil
}

// MarshalRational returns a new version-1 frame with normalized numerator and
// positive denominator. Encoding has no fresh resource budget.
func MarshalRational(value rational.Rational) ([]byte, error) {
	result := appendSigned(header(kindRational), value.Numerator())

	return appendMagnitude(result, value.Denominator()), nil
}

// UnmarshalRational decodes a canonical reduced rational under explicit limits.
// Unlike rational.Parse, it rejects an unreduced encoding. The result retains
// no input; a zero denominator is malformed syntax, not an arithmetic error.
func UnmarshalRational(data []byte, limits gomath.Limits) (rational.Rational, error) {
	reader, err := newReader(data, kindRational, limits)
	if err != nil {
		return rational.Rational{}, err
	}
	numerator, err := reader.signed()
	if err != nil {
		return rational.Rational{}, invalidEncoding(err)
	}
	denominator, err := reader.magnitude()
	if err != nil {
		return rational.Rational{}, invalidEncoding(err)
	}
	if denominator.Sign() == 0 {
		return rational.Rational{}, invalidEncoding(nil)
	}
	if !reader.done() {
		return rational.Rational{}, invalidEncoding(err)
	}

	result, err := rational.NewChecked(numerator, denominator, limits)
	if err != nil {
		return rational.Rational{}, err
	}
	// Normalization can change an unreduced fraction; reject such a wire alias.
	encoded, err := MarshalRational(result)
	if err != nil || !bytes.Equal(data, encoded) {
		return rational.Rational{}, invalidEncoding(err)
	}

	return result, nil
}

// MarshalDecimal returns a new version-1 coefficient-and-exponent frame,
// retaining SameRepresentation even for zeros. Encoding has no fresh resource
// budget.
func MarshalDecimal(value decimal.Decimal) ([]byte, error) {
	result := appendSigned(header(kindDecimal), value.Coefficient())
	buffer := make([]byte, binary.MaxVarintLen32)
	length := binary.PutVarint(buffer, int64(value.Exponent()))

	return append(result, buffer[:length]...), nil
}

// UnmarshalDecimal decodes a canonical version-1 decimal, preserving
// coefficient and exponent under the constructor's explicit bounds. No input
// buffer is retained.
func UnmarshalDecimal(data []byte, limits gomath.Limits) (decimal.Decimal, error) {
	reader, err := newReader(data, kindDecimal, limits)
	if err != nil {
		return decimal.Decimal{}, err
	}
	coefficient, err := reader.signed()
	if err != nil {
		return decimal.Decimal{}, invalidEncoding(err)
	}
	exponent, err := reader.varint()
	if err != nil {
		return decimal.Decimal{}, invalidEncoding(err)
	}
	if exponent < -1<<31 {
		return decimal.Decimal{}, invalidEncoding(nil)
	}
	if exponent > 1<<31-1 {
		return decimal.Decimal{}, invalidEncoding(nil)
	}
	if !reader.done() {
		return decimal.Decimal{}, invalidEncoding(err)
	}

	result, err := decimal.FromBig(coefficient, int32(exponent), limits)
	if err != nil {
		return decimal.Decimal{}, err
	}
	encoded, err := MarshalDecimal(result)
	if err != nil || !bytes.Equal(data, encoded) {
		return decimal.Decimal{}, invalidEncoding(err)
	}

	return result, nil
}

// MarshalFloat returns a new version-1 frame containing math/big's float Gob
// payload and the shared rounding mode. Numeric value, signed zero, binary
// precision and policy are encoded; encoding has no fresh resource budget.
func MarshalFloat(value bigfloat.Float) ([]byte, error) {
	return marshalFloat(value, (*big.Float).GobEncode)
}

func marshalFloat(value bigfloat.Float, encode func(*big.Float) ([]byte, error)) ([]byte, error) {
	payload, err := encode(value.Big())
	if err != nil {
		return nil, fmt.Errorf("encode big float: %w", err)
	}
	if payload == nil {
		return nil, fmt.Errorf("%w: empty big float encoding", gomath.ErrInvalidSyntax)
	}
	result := append(header(kindFloat), byte(value.Rounding()))
	result = appendLength(result, len(payload))

	return append(result, payload...), nil
}

// UnmarshalFloat decodes a canonical version-1 Float under explicit limits and
// the encoded precision/rounding policy. Precision must be positive: a frame of
// the unconstructed zero Float is not accepted. No input buffer is retained.
func UnmarshalFloat(data []byte, limits gomath.Limits) (bigfloat.Float, error) {
	reader, err := newReader(data, kindFloat, limits)
	if err != nil {
		return bigfloat.Float{}, err
	}
	rounding, err := reader.byte()
	if err != nil {
		return bigfloat.Float{}, invalidEncoding(err)
	}
	roundingMode := gomath.RoundingMode(rounding)
	if !validFloatRounding(roundingMode) {
		return bigfloat.Float{}, gomath.ErrInvalidSyntax
	}
	payload, err := reader.bytes()
	if err != nil {
		return bigfloat.Float{}, invalidEncoding(err)
	}
	if !reader.done() {
		return bigfloat.Float{}, invalidEncoding(err)
	}
	var decoded big.Float
	if err := decoded.GobDecode(payload); err != nil {
		return bigfloat.Float{}, invalidEncoding(err)
	}
	result, err := bigfloat.FromBig(&decoded, bigfloat.Context{
		Precision: decoded.Prec(),
		Rounding:  roundingMode,
		Limits:    limits,
	})
	if err != nil {
		return bigfloat.Float{}, err
	}
	encoded, err := MarshalFloat(result.Value)
	if err != nil || !bytes.Equal(data, encoded) {
		return bigfloat.Float{}, invalidEncoding(err)
	}

	return result.Value, nil
}

func validFloatRounding(mode gomath.RoundingMode) bool {
	switch mode {
	case gomath.RoundHalfEven, gomath.RoundHalfUp, gomath.RoundDown,
		gomath.RoundUp, gomath.RoundCeiling, gomath.RoundFloor:
		return true
	case gomath.RoundHalfDown:
		// Binary floats cannot represent half-down rounding; see bigfloat.
		return false
	default:
		return false
	}
}

type reader struct {
	data   []byte
	offset int
}

func newReader(data []byte, kind byte, limits gomath.Limits) (*reader, error) {
	if err := limits.Validate(); err != nil {
		return nil, err
	}
	maximumBytes := limits.MaxIntermediateBits/8 + 64
	if len(data) > maximumBytes {
		return nil, fmt.Errorf("%w: binary payload size", gomath.ErrLimitExceeded)
	}
	if len(data) < 4 {
		return nil, gomath.ErrInvalidSyntax
	}
	if data[0] != magic[0] {
		return nil, gomath.ErrInvalidSyntax
	}
	if data[1] != magic[1] {
		return nil, gomath.ErrInvalidSyntax
	}
	if data[2] != version {
		return nil, gomath.ErrInvalidSyntax
	}
	if data[3] != kind {
		return nil, gomath.ErrInvalidSyntax
	}

	return &reader{data: data, offset: 4}, nil
}

func (r *reader) signed() (*big.Int, error) {
	sign, err := r.byte()
	if err != nil {
		return nil, gomath.ErrInvalidSyntax
	}
	if sign > 2 {
		return nil, gomath.ErrInvalidSyntax
	}
	magnitude, err := r.magnitude()
	if err != nil {
		return nil, err
	}
	switch sign {
	case 0:
		if magnitude.Sign() != 0 {
			return nil, gomath.ErrInvalidSyntax
		}
	default:
		if magnitude.Sign() == 0 {
			return nil, gomath.ErrInvalidSyntax
		}
	}
	if sign == 2 {
		magnitude.Neg(magnitude)
	}

	return magnitude, nil
}

func (r *reader) magnitude() (*big.Int, error) {
	payload, err := r.bytes()
	if err != nil {
		return nil, err
	}
	if len(payload) > 0 && payload[0] == 0 {
		return nil, gomath.ErrInvalidSyntax
	}

	return new(big.Int).SetBytes(payload), nil
}

func (r *reader) bytes() ([]byte, error) {
	length, count := binary.Uvarint(r.data[r.offset:])
	if count <= 0 {
		return nil, gomath.ErrInvalidSyntax
	}
	r.offset += count
	if length > uint64(len(r.data)-r.offset) { // #nosec G115 -- Reader operations maintain offset within data; remaining bytes are a nonnegative host int.
		return nil, gomath.ErrInvalidSyntax
	}
	result := r.data[r.offset : r.offset+int(length)] // #nosec G115 -- The decoded length was bounded by remaining slice bytes above, so it fits int and the slice end.
	r.offset += int(length)                           // #nosec G115 -- The decoded length was bounded by remaining slice bytes above, so the updated offset fits int.

	return result, nil
}

func (r *reader) varint() (int64, error) {
	value, count := binary.Varint(r.data[r.offset:])
	if count <= 0 {
		return 0, gomath.ErrInvalidSyntax
	}
	r.offset += count

	return value, nil
}

func (r *reader) byte() (byte, error) {
	if r.offset >= len(r.data) {
		return 0, gomath.ErrInvalidSyntax
	}
	value := r.data[r.offset]
	r.offset++

	return value, nil
}

func (r *reader) done() bool { return r.offset == len(r.data) }

func header(kind byte) []byte { return []byte{magic[0], magic[1], version, kind} }

func appendSigned(destination []byte, value *big.Int) []byte {
	sign := byte(0)
	if value.Sign() > 0 {
		sign = 1
	} else if value.Sign() < 0 {
		sign = 2
	}
	destination = append(destination, sign)

	return appendMagnitude(destination, new(big.Int).Abs(value))
}

func appendMagnitude(destination []byte, value *big.Int) []byte {
	payload := value.Bytes()
	destination = appendLength(destination, len(payload))

	return append(destination, payload...)
}

func appendLength(destination []byte, length int) []byte {
	buffer := make([]byte, binary.MaxVarintLen64)
	count := binary.PutUvarint(buffer, uint64(length)) // #nosec G115 -- Both callers supply len(payload), a nonnegative host int that fits uint64.

	return append(destination, buffer[:count]...)
}

func invalidEncoding(error) error { return gomath.ErrInvalidSyntax }
