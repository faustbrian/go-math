package decimal_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	gomath "github.com/faustbrian/go-math"
	"github.com/faustbrian/go-math/decimal"
)

// FuzzParseContextAndRoundTrip varies grammar flags with 256 input digits, 512
// output digits and exponent magnitude 256. Accepted values retain numeric
// text/JSON identity and their additive inverse under a bounded context; errors
// retain one bounded terminal category.
func FuzzParseContextAndRoundTrip(f *testing.F) {
	for _, seed := range []string{
		"0", "-1.25", "1e10", "0.000001", strings.Repeat("9", 256),
		strings.Repeat("9", 257), "12x4e2147483648", "1e+0000000000x",
	} {
		f.Add(seed, uint8(9))
	}
	f.Fuzz(func(t *testing.T, input string, precisionByte uint8) {
		limits := gomath.DefaultLimits()
		limits.MaxInputDigits = 256
		limits.MaxOutputDigits = 512
		limits.MaxExponentMagnitude = 256
		value, err := decimal.ParseWithOptions(input, decimal.ParseOptions{
			AllowExponent: precisionByte&8 != 0, AllowPlus: precisionByte&16 != 0,
			AllowUnderscores:  precisionByte&32 != 0,
			AllowLeadingZeros: precisionByte&64 != 0,
			AllowWhitespace:   precisionByte&128 != 0,
			Limits:            limits,
		})
		if err != nil {
			assertFuzzDecimalError(t, err)
			return
		}
		roundTripLimits := limits
		roundTripLimits.MaxInputDigits = limits.MaxOutputDigits
		roundTrip, err := decimal.ParseWithOptions(value.String(), decimal.ParseOptions{
			AllowLeadingZeros: true, Limits: roundTripLimits,
		})
		if err != nil || !roundTrip.Equal(value) {
			t.Fatalf("round trip changed %s: %v", value, err)
		}
		precision := uint32(precisionByte%8 + 1)
		result, err := (decimal.Context{
			Precision: precision, MinExponent: -100, MaxExponent: 100,
			Rounding: decimal.HalfEven, Limits: limits,
		}).Add(context.Background(), value, value.Neg())
		if err != nil || !result.Value.IsZero() {
			t.Fatalf("additive inverse failed: %s, %v", result.Value, err)
		}
		data, err := json.Marshal(value)
		if err != nil || len(data) < 2 || data[0] != '"' {
			t.Fatalf("unsafe JSON encoding %q: %v", data, err)
		}
		var decoded decimal.Decimal
		if err := decoded.UnmarshalJSON(data); err != nil || !decoded.Equal(value) {
			t.Fatalf("JSON round trip changed %s: %v", value, err)
		}
	})
}

func assertFuzzDecimalError(t *testing.T, err error) {
	t.Helper()
	if len(err.Error()) > 128 {
		t.Fatalf("unbounded parser diagnostic of %d bytes", len(err.Error()))
	}
	matches := 0
	for _, category := range []error{
		gomath.ErrInvalidArgument, gomath.ErrInvalidSyntax, gomath.ErrLimitExceeded,
	} {
		if errors.Is(err, category) {
			matches++
		}
	}
	if matches != 1 {
		t.Fatalf("parser error matches %d terminal categories: %v", matches, err)
	}
}

// FuzzJSONDecoding sends arbitrary JSON bytes through encoding/json into an
// existing Decimal. Failures must preserve its representation; accepted strings
// must re-encode as JSON strings and retain the decoded representation on the
// next round trip.
func FuzzJSONDecoding(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte(`"0"`), []byte(`"-1.25"`), []byte(`1.25`),
		[]byte(`"1" true`), []byte(`null`), []byte(`"\u0661"`),
		{0xff, 0xfe, 0xfd},
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input []byte) {
		original := decimal.MustParse("123.45")
		decoded := original
		err := json.Unmarshal(input, &decoded)
		if err != nil {
			if !decoded.SameRepresentation(original) {
				t.Fatalf("failed JSON decode mutated destination to %s: %v", decoded, err)
			}
			return
		}
		encoded, err := json.Marshal(decoded)
		if err != nil || len(encoded) < 2 || encoded[0] != '"' {
			t.Fatalf("unsafe canonical JSON %q: %v", encoded, err)
		}
		var roundTrip decimal.Decimal
		if err := json.Unmarshal(encoded, &roundTrip); err != nil || !roundTrip.SameRepresentation(decoded) {
			t.Fatalf("JSON round trip changed %s: %v", decoded, err)
		}
	})
}

// FuzzSQLScan sends arbitrary driver text through Scan as string and []byte.
// Both must agree with Parse; failures must leave the receiver unchanged and
// accepted values must survive a Value/Scan round trip with their
// representation.
func FuzzSQLScan(f *testing.F) {
	for _, seed := range []string{
		"0", "0.000000", "-12345678901234.567890", "1.500000", "NaN", "Infinity",
		"-Infinity", "1e5", " 1", "", "\x00", "00.1",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		original := decimal.MustParse("123.45")
		parsed, parseErr := decimal.Parse(input)
		for _, src := range []any{input, []byte(input)} {
			scanned := original
			err := scanned.Scan(src)
			if (err == nil) != (parseErr == nil) {
				t.Fatalf("Scan(%T) error = %v, Parse error = %v", src, err, parseErr)
			}
			if err != nil {
				if !scanned.SameRepresentation(original) {
					t.Fatalf("failed Scan(%T) mutated the receiver to %s: %v", src, scanned, err)
				}
				continue
			}
			if !scanned.SameRepresentation(parsed) {
				t.Fatalf("Scan(%T) = %s, Parse = %s", src, scanned, parsed)
			}
			value, err := scanned.Value()
			if err != nil {
				t.Fatalf("Value() error = %v", err)
			}
			var roundTrip decimal.Decimal
			if err := roundTrip.Scan(value); err != nil || !roundTrip.Equal(scanned) {
				t.Fatalf("Value/Scan round trip changed %s: %v", scanned, err)
			}
		}
	})
}
