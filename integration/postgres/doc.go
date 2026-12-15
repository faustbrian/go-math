// Package postgres holds the PostgreSQL round-trip tests for decimal SQL
// scanning. It is a non-releasable test module so the go-math root module
// keeps no database driver dependency. The tests run when
// GOMATH_TEST_DATABASE_URL names a disposable PostgreSQL database.
package postgres
