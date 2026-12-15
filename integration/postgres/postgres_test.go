package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	gomath "github.com/faustbrian/go-math"
	"github.com/faustbrian/go-math/decimal"
	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// numericValues fit numeric(20,6) and keep its six fractional places.
var numericValues = []string{
	"12345678901234.567890",
	"-99999999999999.999999",
	"0.000001",
	"1.500000",
	"0.000000",
}

func databaseURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("GOMATH_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("GOMATH_TEST_DATABASE_URL is not configured")
	}
	return url
}

// overLimit has 21 significant digits, one more than the 20 that the tests'
// SQLScanner limits admit.
const overLimit = "SELECT 123456789012345.567890::numeric(21,6)"

func twentyDigitLimits() gomath.Limits {
	limits := gomath.DefaultLimits()
	limits.MaxInputDigits = 20
	return limits
}

func TestPgxNativeRoundTripsNumeric(t *testing.T) {
	url := databaseURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	connection, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close(context.Background()) })
	if _, err = connection.Exec(ctx, `CREATE TEMP TABLE prices (id int PRIMARY KEY, amount numeric(20,6))`); err != nil {
		t.Fatal(err)
	}

	for id, input := range numericValues {
		want := decimal.MustParse(input)
		if _, err := connection.Exec(ctx, `INSERT INTO prices VALUES ($1, $2)`, id, want); err != nil {
			t.Fatalf("insert %s: %v", input, err)
		}
		for _, format := range []int16{pgx.TextFormatCode, pgx.BinaryFormatCode} {
			var got decimal.Decimal
			err := connection.QueryRow(ctx, `SELECT amount FROM prices WHERE id = $1`,
				pgx.QueryResultFormats{format}, id).Scan(&got)
			if err != nil {
				t.Fatalf("scan %s (format %d): %v", input, format, err)
			}
			// pgx's native numeric text drops the scale of zero, so zero is
			// compared by value; every other value keeps its representation.
			if !got.SameRepresentation(want) && (!want.IsZero() || !got.IsZero()) {
				t.Fatalf("pgx round trip %s (format %d) = %s", input, format, got)
			}
		}
	}

	var nullable sql.Null[decimal.Decimal]
	if err := connection.QueryRow(ctx, `SELECT NULL::numeric(20,6)`).Scan(&nullable); err != nil || nullable.Valid {
		t.Fatalf("scan NULL into sql.Null = %#v, %v; want invalid", nullable, err)
	}
	var plain decimal.Decimal
	if err := connection.QueryRow(ctx, `SELECT NULL::numeric(20,6)`).Scan(&plain); !errors.Is(err, gomath.ErrInvalidArgument) {
		t.Fatalf("scan NULL into Decimal error = %v, want ErrInvalidArgument", err)
	}
	var bounded decimal.Decimal
	err = connection.QueryRow(ctx, overLimit).Scan(&decimal.SQLScanner{Target: &bounded, Limits: twentyDigitLimits()})
	if !errors.Is(err, decimal.ErrLimit) {
		t.Fatalf("scan over-limit value error = %v, want ErrLimit", err)
	}
}

func TestDatabaseSQLRoundTripsNumeric(t *testing.T) {
	url := databaseURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	database, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	// Temporary tables belong to one session, so pin a single connection.
	connection, err := database.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	if _, err = connection.ExecContext(ctx, `CREATE TEMP TABLE prices (id int PRIMARY KEY, amount numeric(20,6))`); err != nil {
		t.Fatal(err)
	}

	for id, input := range numericValues {
		want := decimal.MustParse(input)
		if _, err := connection.ExecContext(ctx, `INSERT INTO prices VALUES ($1, $2)`, id, want); err != nil {
			t.Fatalf("insert %s: %v", input, err)
		}
		var got decimal.Decimal
		if err := connection.QueryRowContext(ctx, `SELECT amount FROM prices WHERE id = $1`, id).Scan(&got); err != nil {
			t.Fatalf("scan %s: %v", input, err)
		}
		if !got.SameRepresentation(want) {
			t.Fatalf("database/sql round trip %s = %s", input, got)
		}
	}

	var nullable sql.Null[decimal.Decimal]
	if err := connection.QueryRowContext(ctx, `SELECT NULL::numeric(20,6)`).Scan(&nullable); err != nil || nullable.Valid {
		t.Fatalf("scan NULL into sql.Null = %#v, %v; want invalid", nullable, err)
	}
	var bounded decimal.Decimal
	err = connection.QueryRowContext(ctx, overLimit).Scan(&decimal.SQLScanner{Target: &bounded, Limits: twentyDigitLimits()})
	if !errors.Is(err, decimal.ErrLimit) {
		t.Fatalf("scan over-limit value error = %v, want ErrLimit", err)
	}
	// numeric(20,6) itself rejects a value with 15 integer digits on write.
	if _, err := connection.ExecContext(ctx, `INSERT INTO prices VALUES (99, $1)`,
		decimal.MustParse("123456789012345.5")); err == nil {
		t.Fatal("numeric(20,6) accepted a value with 15 integer digits")
	}
}
