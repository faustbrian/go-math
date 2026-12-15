package decimal

import (
	"database/sql/driver"
	"fmt"
	"math/big"

	gomath "github.com/faustbrian/go-math"
)

// Value implements driver.Valuer with MarshalText's expanded base-10 text, so
// a SQL numeric or decimal column receives the exact value without a binary
// float conversion. Trailing fractional zeros are kept, as in "1.500000";
// positive-exponent zero is sent as "0".
func (d Decimal) Value() (driver.Value, error) { return d.canonicalText(), nil }

// Scan implements sql.Scanner with DefaultLimits. It accepts the text forms
// that drivers return for numeric and decimal columns (string or []byte in
// Parse's strict grammar) and int64. Use SQLScanner for tighter limits.
//
// SQL NULL is rejected; scan a nullable column into sql.Null[Decimal]. float64
// is rejected because a binary float does not carry the exact decimal value;
// cast such a column to text or numeric in the query instead. NaN and infinity
// are rejected as Parse rejects them. Errors do not echo the source value.
// Failure leaves the receiver unchanged; success retains no source bytes.
// Mutation requires exclusive access to the receiver.
func (d *Decimal) Scan(src any) error {
	return scanSQL(d, src, gomath.DefaultLimits())
}

// SQLScanner scans one SQL value into Target with caller-selected limits. Pass
// a pointer to it as a scan destination:
//
//	err := row.Scan(&decimal.SQLScanner{Target: &price, Limits: limits})
//
// It applies Decimal.Scan's rules, except that Limits must pass Validate and
// bound the scanned digits, exponent and rendered output. A value beyond them
// fails with ErrLimit and leaves Target unchanged.
type SQLScanner struct {
	// Target receives the scanned value; it must be non-nil.
	Target *Decimal
	// Limits bounds admission; the zero value is invalid.
	Limits gomath.Limits
}

// Scan implements sql.Scanner for Target.
func (s *SQLScanner) Scan(src any) error {
	if s == nil {
		return fmt.Errorf("%w: nil SQLScanner", gomath.ErrInvalidArgument)
	}

	return scanSQL(s.Target, src, s.Limits)
}

func scanSQL(target *Decimal, src any, limits gomath.Limits) error {
	if target == nil {
		return fmt.Errorf("%w: nil Decimal receiver", gomath.ErrInvalidArgument)
	}
	var (
		value Decimal
		err   error
	)
	switch source := src.(type) {
	case string:
		value, err = ParseWithOptions(source, ParseOptions{Limits: limits})
	case []byte:
		// Apply ParseWithOptions' raw-byte bound before copying the driver's
		// buffer into a string, so an oversized value is not duplicated first.
		if err = limits.Validate(); err != nil {
			return err
		}
		if len(source) > saturatedTwicePlus(limits.MaxInputDigits, 64) {
			return fmt.Errorf("%w: decimal input bytes", gomath.ErrLimitExceeded)
		}
		value, err = ParseWithOptions(string(source), ParseOptions{Limits: limits})
	case int64:
		value, err = FromBig(big.NewInt(source), 0, limits)
	case nil:
		return fmt.Errorf("%w: SQL NULL; scan into sql.Null[decimal.Decimal]", gomath.ErrInvalidArgument)
	case float64:
		return fmt.Errorf("%w: SQL float64 is not an exact decimal", gomath.ErrInvalidArgument)
	default:
		return fmt.Errorf("%w: unsupported SQL source type %T", gomath.ErrInvalidArgument, src)
	}
	if err != nil {
		return err
	}
	*target = value

	return nil
}
