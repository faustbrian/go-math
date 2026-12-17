# Contributing

## Before Editing

1. Read [`AGENTS.md`](AGENTS.md) and the affected package's documentation.
2. Run ordinary Go tests for the affected package before editing.
3. Identify direct consumers of any changed public contract.
4. Preserve unrelated work and generated/corpus provenance.

## Changes

Keep commits focused and conventional. Update every affected changelog with
the behavior and migration impact. Public API changes require compatibility
evidence and documentation. Specification behavior requires a decision record,
fixture coverage, and interoperability evidence.

New direct dependencies and dependency updates must follow the
[dependency governance policy](AGENTS.md#dependencies-and-supply-chain). Package-local
update bots are forbidden; the root policy owns every module and action update.

Specification-backed changes must follow the
[specification governance contract](AGENTS.md#design), update
the affected stable entries in the
[specification decision register](docs/specification-decisions.md), and complete
the Specification Decisions section of the pull request template. An
unresolved interpretation or stale source pin is release-blocking; peer
behavior cannot silently select policy. Superseded identifiers and all prior
digests remain in the register and history instead of being erased.

Selected mutation gates must finish with zero surviving viable mutants.

Do not fork shared verification workflows or add permanent replacements,
machine-specific paths, bypass flags, broad mutation exclusions or aggregate
quality metrics that hide a failing package.

## Verification

`scripts/check.sh` runs the same checks as CI: `go vet`, `go test -race`, the
glippy lint configured in `.glippy.toml`, govulncheck and gosec. Tool versions
are pinned in `tools/go.mod`, so the Go toolchain is the only prerequisite.
Run one step with `scripts/check.sh test` (or `vet`, `lint`, `vuln`, `gosec`).
`API_BASE=<commit> scripts/check.sh api` fails on incompatible API changes
since that commit; CI runs it against the pull request's base.

Use Go 1.27.2 for development and CI; the public minimum remains Go 1.27.0.
No module declares services or test tags. `benchmarks/comparison` and
`integration/postgres` are not API-compared, and `benchmarks/comparison` runs
without the race detector, as before.

CI also runs `scripts/check-api-compat.sh` (the `go doc -short` snapshot in
`compat/public-api.txt`), `scripts/check-architecture.sh`,
`scripts/check-provenance.sh` and a 10,000-iteration fuzz smoke for each of the
eight native fuzz targets. Preserve the authority fixtures and explicit skip
accounting. Select the native target and package affected by your change for
longer exploration:

```bash
go test ./decimal -run '^$' -fuzz '^FuzzParseContextAndRoundTrip$' -fuzztime=2s
```

Select directly affected numeric consumers for contract changes. Report failing
or unavailable checks without claiming release readiness. CI/configuration-only
changes do not require a library release.

glippy accepts the existing findings recorded in each module's `.glippy-baseline.json`; new
findings fail. Fix a finding, or suppress it inline with
`//glippy:ignore <rule> <reason>`. Regenerate the baseline after fixing
findings with:

```bash
GOWORK=off go tool -modfile=tools/go.mod glippy lint --config=.glippy.toml --generate-baseline=.glippy-baseline.json ./...
```

Secret scanning runs gitleaks with `.gitleaks.toml`. Reviewed false positives
go in `.gitleaksignore` as exact finding fingerprints.

## Adding A Module

Follow [repository structure policy](AGENTS.md#repository-structure). New modules
require an explicit purpose, ownership boundary, dependency review, full
quality gates, documentation, changelog, license, security policy and
compatibility plan.
