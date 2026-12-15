.PHONY: api architecture docs postgres provenance

api:
	./scripts/check-api-compat.sh

architecture:
	./scripts/check-architecture.sh

docs:
	./scripts/check-docs.sh

provenance:
	./scripts/check-provenance.sh

# Needs a disposable PostgreSQL database; no gate runs it because go-math
# declares no required service.
postgres:
	cd integration/postgres && \
		GOMATH_TEST_DATABASE_URL="$${GOMATH_TEST_DATABASE_URL:-$${TEST_DATABASE_URL:?}}" \
		go test -count=1 -run '^Test(PgxNative|DatabaseSQL)RoundTripsNumeric$$' ./...
