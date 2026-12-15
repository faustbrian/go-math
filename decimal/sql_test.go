package decimal_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"math/big"
	"runtime"
	"strings"
	"testing"
	"time"

	gomath "github.com/faustbrian/go-math"
	"github.com/faustbrian/go-math/decimal"
)

func TestScanAcceptsDriverTextAndIntegers(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		src  any
		want string
	}{
		{name: "postgres numeric(20,6) text", src: "12345678901234.567890", want: "12345678901234.567890"},
		{name: "trailing zeros keep their scale", src: []byte("1.500000"), want: "1.500000"},
		{name: "negative", src: "-0.000001", want: "-0.000001"},
		{name: "zero with scale", src: "0.000000", want: "0.000000"},
		{name: "int64", src: int64(-9223372036854775808), want: "-9223372036854775808"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var got decimal.Decimal
			if err := got.Scan(test.src); err != nil {
				t.Fatalf("Scan(%#v) error = %v", test.src, err)
			}
			if want := decimal.MustParse(test.want); !got.SameRepresentation(want) {
				t.Fatalf("Scan(%#v) = %s, want representation %s", test.src, got, want)
			}
		})
	}
}

func TestScanRejectsInexactNullAndInvalidSources(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		src  any
		want error
	}{
		{name: "NULL", src: nil, want: gomath.ErrInvalidArgument},
		{name: "float64", src: float64(1.5), want: gomath.ErrInvalidArgument},
		{name: "bool", src: true, want: gomath.ErrInvalidArgument},
		{name: "time", src: time.Unix(0, 0), want: gomath.ErrInvalidArgument},
		{name: "postgres NaN", src: "NaN", want: decimal.ErrInvalid},
		{name: "postgres Infinity", src: []byte("Infinity"), want: decimal.ErrInvalid},
		{name: "exponent", src: "1e5", want: decimal.ErrInvalid},
		{name: "padding", src: " 1.5", want: decimal.ErrInvalid},
		{name: "empty", src: "", want: decimal.ErrInvalid},
		{name: "over default digits", src: strings.Repeat("9", 100_001), want: decimal.ErrLimit},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := decimal.MustParse("7.25")
			err := got.Scan(test.src)
			if !errors.Is(err, test.want) {
				t.Fatalf("Scan() error = %v, want %v", err, test.want)
			}
			if !got.SameRepresentation(decimal.MustParse("7.25")) {
				t.Fatalf("failed Scan() changed the receiver to %s", got)
			}
		})
	}

	var receiver *decimal.Decimal
	if err := receiver.Scan("1"); !errors.Is(err, gomath.ErrInvalidArgument) {
		t.Fatalf("nil receiver Scan() error = %v, want ErrInvalidArgument", err)
	}
}

func TestScanErrorsDoNotEchoSource(t *testing.T) {
	t.Parallel()

	var value decimal.Decimal
	for _, src := range []any{"secret-123", []byte("secret-123"), strings.Repeat("7", 100_001)} {
		if err := value.Scan(src); err == nil || strings.Contains(err.Error(), "secret") ||
			strings.Contains(err.Error(), "7777") {
			t.Fatalf("Scan() error = %v, want an input-free error", err)
		}
	}
}

func TestSQLScannerAppliesCallerLimits(t *testing.T) {
	t.Parallel()

	limits := gomath.DefaultLimits()
	limits.MaxInputDigits = 20
	price := decimal.MustParse("1")

	if err := (&decimal.SQLScanner{Target: &price, Limits: limits}).Scan("12345678901234.567890"); err != nil {
		t.Fatalf("Scan(20 digits) error = %v", err)
	}
	if !price.SameRepresentation(decimal.MustParse("12345678901234.567890")) {
		t.Fatalf("Scan(20 digits) = %s", price)
	}
	for _, src := range []any{"123456789012345.567890", []byte("0.000000000000000000001")} {
		err := (&decimal.SQLScanner{Target: &price, Limits: limits}).Scan(src)
		if !errors.Is(err, decimal.ErrLimit) {
			t.Fatalf("Scan(21 digits) error = %v, want ErrLimit", err)
		}
		if !price.SameRepresentation(decimal.MustParse("12345678901234.567890")) {
			t.Fatalf("failed Scan() changed the target to %s", price)
		}
	}

	limits.MaxInputDigits = 3
	if err := (&decimal.SQLScanner{Target: &price, Limits: limits}).Scan(int64(1234)); !errors.Is(err, decimal.ErrLimit) {
		t.Fatalf("Scan(int64 over limit) error = %v, want ErrLimit", err)
	}
	if err := (&decimal.SQLScanner{Target: &price}).Scan("1"); !errors.Is(err, gomath.ErrInvalidArgument) {
		t.Fatalf("Scan(zero limits) error = %v, want ErrInvalidArgument", err)
	}
	if err := (&decimal.SQLScanner{Limits: limits}).Scan("1"); !errors.Is(err, gomath.ErrInvalidArgument) {
		t.Fatalf("Scan(nil target) error = %v, want ErrInvalidArgument", err)
	}
	var scanner *decimal.SQLScanner
	if err := scanner.Scan("1"); !errors.Is(err, gomath.ErrInvalidArgument) {
		t.Fatalf("nil SQLScanner Scan() error = %v, want ErrInvalidArgument", err)
	}
}

func TestValueSendsExactText(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]string{
		"12345678901234.567890": "12345678901234.567890",
		"-0.000001":             "-0.000001",
		"0.000000":              "0.000000",
	} {
		got, err := decimal.MustParse(input).Value()
		if err != nil || got != want {
			t.Fatalf("Value(%s) = %#v, %v; want %q", input, got, err, want)
		}
	}
	positiveExponentZero, err := decimal.FromBig(new(big.Int), 3, gomath.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := positiveExponentZero.Value(); err != nil || got != "0" {
		t.Fatalf("Value(0e3) = %#v, %v; want \"0\"", got, err)
	}
	if got, err := decimal.New(1200).Value(); err != nil || got != "1200" {
		t.Fatalf("Value(1200) = %#v, %v; want \"1200\"", got, err)
	}
	if !driver.IsValue(mustValue(t, decimal.MustParse("1.5"))) {
		t.Fatal("Value() did not return a driver.Value")
	}
}

func TestDatabaseSQLRoundTripsDecimalsAndNulls(t *testing.T) {
	t.Parallel()

	database := sql.OpenDB(echoConnector{})
	t.Cleanup(func() { _ = database.Close() })
	ctx := context.Background()

	for _, input := range []string{"12345678901234.567890", "-0.000001", "0.000000", "99999999999999.999999"} {
		var got decimal.Decimal
		if err := database.QueryRowContext(ctx, "echo", decimal.MustParse(input)).Scan(&got); err != nil {
			t.Fatalf("round trip %s error = %v", input, err)
		}
		if !got.SameRepresentation(decimal.MustParse(input)) {
			t.Fatalf("round trip %s = %s", input, got)
		}
	}

	var nullable sql.Null[decimal.Decimal]
	if err := database.QueryRowContext(ctx, "echo", nil).Scan(&nullable); err != nil || nullable.Valid {
		t.Fatalf("Scan(NULL into sql.Null) = %#v, %v; want invalid without error", nullable, err)
	}
	if err := database.QueryRowContext(ctx, "echo", decimal.MustParse("1.50")).Scan(&nullable); err != nil ||
		!nullable.Valid || !nullable.V.SameRepresentation(decimal.MustParse("1.50")) {
		t.Fatalf("Scan(1.50 into sql.Null) = %#v, %v", nullable, err)
	}
	var notNullable decimal.Decimal
	if err := database.QueryRowContext(ctx, "echo", nil).Scan(&notNullable); !errors.Is(err, gomath.ErrInvalidArgument) {
		t.Fatalf("Scan(NULL into Decimal) error = %v, want ErrInvalidArgument", err)
	}

	limits := gomath.DefaultLimits()
	limits.MaxInputDigits = 20
	var bounded decimal.Decimal
	err := database.QueryRowContext(ctx, "echo", decimal.MustParse("123456789012345.567890")).
		Scan(&decimal.SQLScanner{Target: &bounded, Limits: limits})
	if !errors.Is(err, decimal.ErrLimit) {
		t.Fatalf("Scan(out-of-limit value) error = %v, want ErrLimit", err)
	}
}

func mustValue(t *testing.T, value decimal.Decimal) driver.Value {
	t.Helper()
	got, err := value.Value()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// echoConnector is a database/sql driver whose single query returns its one
// argument as the only column, as a driver returns numeric column text.
type echoConnector struct{}

func (echoConnector) Connect(context.Context) (driver.Conn, error) { return echoConn{}, nil }
func (echoConnector) Driver() driver.Driver                        { return echoDriver{} }

type echoDriver struct{}

func (echoDriver) Open(string) (driver.Conn, error) { return echoConn{}, nil }

type echoConn struct{}

func (echoConn) Prepare(string) (driver.Stmt, error) { return echoStmt{}, nil }
func (echoConn) Close() error                        { return nil }
func (echoConn) Begin() (driver.Tx, error)           { return nil, errors.New("transactions unsupported") }

type echoStmt struct{}

func (echoStmt) Close() error  { return nil }
func (echoStmt) NumInput() int { return 1 }
func (echoStmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("exec unsupported")
}

func (echoStmt) Query(args []driver.Value) (driver.Rows, error) {
	value := args[0]
	if text, ok := value.(string); ok {
		// Drivers commonly return numeric column text as []byte.
		value = []byte(text)
	}
	return &echoRows{value: value}, nil
}

type echoRows struct {
	value driver.Value
	done  bool
}

func (*echoRows) Columns() []string { return []string{"value"} }
func (*echoRows) Close() error      { return nil }
func (r *echoRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.value
	return nil
}

// TestScanBoundsByteSourcesBeforeCopying runs without t.Parallel so the heap
// counters see only its own allocations.
func TestScanBoundsByteSourcesBeforeCopying(t *testing.T) {
	limits := gomath.DefaultLimits()
	limits.MaxInputDigits = 20
	// One byte over the 2*MaxInputDigits+64 raw bound that Parse applies.
	oversized := []byte(strings.Repeat("1", 2*20+64+1))
	target := decimal.MustParse("7.25")
	if err := (&decimal.SQLScanner{Target: &target, Limits: limits}).Scan(oversized); !errors.Is(err, decimal.ErrLimit) {
		t.Fatalf("Scan(oversized bytes) error = %v, want ErrLimit", err)
	}
	if !target.SameRepresentation(decimal.MustParse("7.25")) {
		t.Fatalf("failed Scan() changed the target to %s", target)
	}
	if err := (&decimal.SQLScanner{Target: &target}).Scan([]byte("1")); !errors.Is(err, gomath.ErrInvalidArgument) {
		t.Fatalf("Scan(bytes, zero limits) error = %v, want ErrInvalidArgument", err)
	}

	huge := make([]byte, 8<<20)
	for index := range huge {
		huge[index] = '9'
	}
	var value decimal.Decimal
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for range 8 {
		if err := value.Scan(huge); !errors.Is(err, decimal.ErrLimit) {
			t.Fatalf("Scan(8 MiB bytes) error = %v, want ErrLimit", err)
		}
	}
	runtime.ReadMemStats(&after)
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 1<<20 {
		t.Fatalf("rejecting 8 MiB byte sources allocated %d bytes, want no copy", allocated)
	}
}
