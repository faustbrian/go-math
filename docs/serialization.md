# Conversions and serialization

[Documentation index](README.md)

Integer, rational and decimal text/JSON preserve numeric values when decoded
under sufficient limits; they do not preserve every decimal coefficient/exponent
representation. JSON deliberately emits strings to prevent decoder precision
loss. Binary-float text requires an explicit decode precision/rounding policy;
re-parsing with directed rounding can change the rendered value. Binary codecs
are deterministic,
versioned, and preserve decimal representation and float precision/rounding.
Mutable `math/big` values are copied on input and output.

Narrowing conversions are explicit and fail unless exact. Locale-aware output
and SQL column policy, such as precision, scale and rounding before storage,
belong in consumer adapters because locale and database numeric contracts are
not numeric identity.

## SQL

`decimal.Decimal` implements `driver.Valuer` and `sql.Scanner` in text form, so
it binds to and scans from SQL `numeric` and `decimal` columns through
`database/sql` and pgx without a binary float. `Value` sends MarshalText's
expanded text, keeping fractional trailing zeros. `Scan` accepts driver text
(`string` or `[]byte`) in `Parse`'s strict grammar and `int64`, under
`DefaultLimits`; wrap the destination in `decimal.SQLScanner` to apply tighter
limits. SQL NULL, `float64` and other source types fail with
`ErrInvalidArgument`; scan nullable columns into `sql.Null[decimal.Decimal]`.
PostgreSQL `NaN` and infinities fail with `ErrInvalid`.

The database, not this package, applies a column's precision and scale on
write. A scanned value keeps the scale the driver reports: PostgreSQL
`numeric(20,6)` text through `database/sql` keeps six places, while pgx's
native interface reports a zero as `0` without its scale. The numeric value is
the same in both cases.

The non-releasable `integration/postgres` test module round-trips
`numeric(20,6)` values through pgx native and `database/sql`, including an
over-limit rejection, against the published go-math release. Run it with
`(cd integration/postgres && go test -count=1 ./...)` and `GOMATH_TEST_DATABASE_URL` set
to a disposable database.

