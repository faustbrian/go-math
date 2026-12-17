# Changelog

## Unreleased

### Changed

- Run CI with this repository's own `scripts/check.sh` and standard tools
  pinned in `tools/go.mod`: `go vet`, race-enabled tests, glippy, govulncheck,
  gosec, gitleaks and apidiff, plus the existing API snapshot, architecture
  and provenance scripts. The repository no longer depends on
  go-library-tools; `.golib.yaml`, `modules.json`, `packages.json`, the
  Makefiles, the cspell setup, the API text baseline and the `.verification`
  evidence are removed.

## 1.3.2 - 2026-12-15

### Changed

- Move the APD and Shopspring comparison benchmarks into the non-releasable
  `benchmarks/comparison` module. The maintained-peer differential test now
  checks go-math against recorded peer results, which that module recomputes
  with the live libraries.
  The go-math module no longer requires `github.com/cockroachdb/apd/v3` or
  `github.com/shopspring/decimal`, so consumers no longer get them in their
  module graph. No import path or API changes. The maintained-peer decision
  now records where the peers are pinned and the Shopspring version, v1.6.0,
  that the comparisons use:
  - MATH-DEC-011 sha256:cadc06f7e3f368177fac11c796740d667e5725ac4ec72d3968914e4eca821b47

## 1.3.1 - 2026-12-15

### Added

- Add the non-releasable `integration/postgres` test module, which
  round-trips `numeric(20,6)` through pgx native and `database/sql` against
  go-math v1.3.0 when `GOMATH_TEST_DATABASE_URL` is set.

### Fixed

- Name every rounding mode in the rounding switches, so half-down is
  rejected for binary floats by an explicit case and a new mode fails lint
  instead of silently taking a default branch. Results are unchanged.
- Compare decimal division ratios without truncating large coefficient-digit
  differences or allocating exponent-sized powers of ten, preserving existing
  caller-selected limits and rounding semantics.
- Reject precision-rounding drops outside the existing decimal exponent range
  before narrowing the drop or constructing a divisor, including when trusted
  limits authorize very large coefficients.

### Documentation

- Clarify source contracts for precision, rounding, finite overflow, resource
  admission, cancellation, copied numeric storage and codec representation.
  Document binary-float exceptional infinity panics and directed-rounding
  text limitations, and distinguish numeric law assertions from representation
  preservation.

- Regenerate the API compatibility baseline from the clean v1.1.3 source so
  incidental, unpublished dependency-directory packages are not treated as
  released APIs.

## 1.3.0 - 2026-12-15

### Added

- Add `driver.Valuer` and `sql.Scanner` to `decimal.Decimal`, so values bind to
  and scan from SQL `numeric` and `decimal` columns in exact text form through
  `database/sql` and pgx. `Scan` applies `Parse`'s strict grammar under
  `DefaultLimits` to driver text and also accepts `int64`; `decimal.SQLScanner`
  applies caller-selected limits. SQL NULL, `float64`, NaN and infinities are
  rejected; nullable columns scan into `sql.Null[decimal.Decimal]`.
- Bound `[]byte` scan sources by the parser's raw-byte limit before they are
  copied.
- Revise the governed serialization decision for SQL value binding and
  scanning:
  - MATH-DEC-010 sha256:e2be4bee47986768a4bdcc724969264b0bc1547155be73955d5e35b448973b34

## 1.2.0 - 2026-10-29

### Added

- Add `decimal.ParseOptions.AllowBarePoint`, which admits a mantissa point
  with digits on only one side, such as `.5`, `5.`, `-.5` and, with
  `AllowExponent`, `5.e3`. A lone point and a point with no mantissa digits
  before an exponent remain invalid. The option is off by default, so existing
  parsing is unchanged.

## 1.1.6 - 2026-10-22

### Changed

- Publish the current source and documentation with a fresh immutable tag.
- Build with Go 1.27.3 to address GO-2026-6809 in `crypto/x509`.
  Consumers should use Go 1.27.3 or newer.

## 1.1.5 - 2026-10-06

### Changed

- Refresh the documentation TOML parser lock while preserving numeric APIs,
  arithmetic behavior, and the supported Go toolchain.

## 1.1.3 - 2026-10-03

### Changed

- Use the updated immutable shared CI workflow while retaining the pinned
  library-tool version and numeric compatibility gates.

### Documentation

- Review the changed General Decimal Arithmetic release index while retaining
  the byte-identical arithmetic, testcase-documentation, and archive sources.
  Decimal decisions, supported behavior, and conformance inputs stay fixed.

## 1.1.2 - 2026-09-30

### Security

- Reject decimal context results whose derived exponents exceed the declared
  representable range instead of allowing integer wraparound and runaway
  power-of-ten work.
- Bound high-degree integer-root comparisons before materializing powers and
  use saturating base-ten growth accounting for rational decimal scaling.
- Bound decimal JSON decoding before string allocation, preflight overflow
  coefficients, and preserve underflow rounding without oversized divisors.

## 1.1.1 - 2026-09-13

### Changed

- Register the released public API baseline with the shared compatibility gate
  while retaining the repository-owned API snapshot oracle.

### Documentation

- Clarify root-module version tags and support and vulnerability-reporting
  routes, and strengthen documentation checks for required files, local links,
  public package docs, and executable examples.
- Exclude JavaScript dependency sources from Go API compatibility discovery.
- Bootstrap the pinned Markdown parser dependencies when documentation checks
  run in a clean consumer checkout.

### Changed

- Raise the minimum supported and tested Go toolchain to 1.27.0.
- Run fuzz verification with deterministic execution-count budgets so CI does
  not depend on timer shutdown behavior.

## 1.1.0 - 2026-09-06

### Added

- Add `ErrRandomSource` so callers can classify injected-reader failures while
  retaining safe `errors.Is` and `errors.As` cause traversal.

### Changed

- Classify malformed parser and decoder input separately from crossed
  configured limits, enforce bounded first-conclusive parsing, and use fixed
  input-free diagnostics.
- Bound previously unbounded Integer whitespace, Rational envelopes, and
  Decimal exponent tokens under the documented parser limits.
- Revise the governed parser, defensive-limit, and binary-codec decisions for
  the bounded rejection contract:
  - MATH-DEC-002 sha256:d5bb6be62247fff18b84617b0903bbc062de79f7d63d19838c1b3f944c370531
  - MATH-DEC-009 sha256:d523d6fceb65cad46319f0e1529e03cab26d538baf1718dcba2c10cd825dbfac
  - MATH-DEC-010 sha256:bbd33fb06b179bdcd267f3b8e39c25699419c7711ecd340cc45ac91e0531d5ee

- Use the released `go-library-tools` v1.2.0 CLI and immutable merged
  workflow at `1f9629e5f27418600460b55a50a5b2fc81697fab` while preserving
  package policy and content-addressed verification evidence.
- Adopt the checksum-verified `go-library-tools` v1.4.0 CLI, schema-v2 cohesion
  metadata, repository-local cohesion gate, and immutable W14-enforcement
  workflow while retaining package-owned source, decisions, and evidence.
- Make architecture verification portable to CI runners without `ripgrep` and
  restrict it to repository-owned Go sources.
- Remove the sibling-checkout compatibility command; reverse consumers now
  verify their own compatibility without requiring a monorepo layout.

### Documentation

- Govern the finite General Decimal Arithmetic semantic and corpus boundary
  through the [specification decision register](docs/specification-decisions.md),
  exact authority pins, executable conformance bindings, append-only decision
  history, and explicit maintained-peer gaps:
  - MATH-DEC-001 sha256:bf1c165c9f1dc38c6373deb5a104ab520a2392efd600b71e2cc75c5391303ff0
  - MATH-DEC-002 sha256:6b3149aea3a5fcb70b8bc58bc6618d1275209ee25489875c62e956b4a778d34d
  - MATH-DEC-003 sha256:58fa0f8a0d1d8af32d75659513da17ee3c44b02b086b6cc441f5e4e9c5890511
  - MATH-DEC-004 sha256:3c27045c7e9639a8fe7f8be4c3cad57195fca56521e5778a72cb88cec8321151
  - MATH-DEC-005 sha256:935afbb1f907f4da22212156dc6781175f3370941ac848156cbabd5e20301811
  - MATH-DEC-006 sha256:0bf5610e00555661d051678175d50f4a9d919cee4ce30b5da9838798ee7f67fc
  - MATH-DEC-007 sha256:0dc1ca93c10d999ee4038ce5d2dce1ce9575eb887c1960850b595e515925dba1
  - MATH-DEC-008 sha256:fddf149e8250739ca2f94cce735d77da5dcd6b642c27d76e629a53d7d3cb3c1e
  - MATH-DEC-009 sha256:e97d1a4031a30a04a3a520dd93275630f30114c147ececae10736b5539b3b4dc
  - MATH-DEC-010 sha256:bf3e572531b979dddd588313d43a85daa91b0af71ecc81d7319513704b197f1e
  - MATH-DEC-011 sha256:a1015e23bedf4dbf62a3ffbe2f0d43520ee6fa21abcfb4b12bf53935774f53c8
- Replace archived monorepo links and completed execution artifacts with a
  standalone, human-oriented documentation structure.
- Link the module to the immutable v1.4.0 Golib ecosystem guidance and expose
  the repository-local cohesion command in its contributor entry point.

## 1.0.0 - 2026-08-26

### Changed

- Exclude intentional nested modules from root local-proxy archives so local,
  bootstrap, CI, and public module checksums describe the same source
  boundary.

- Track the pinned documentation-tool lockfile so clean CI checkouts install
  the exact validated cspell dependency.

- Reconcile standalone dependency checksums against deterministic current
  module archives so CI, local verification, and release consumers resolve
  identical content.

- Harden standalone documentation validation with deterministic spelling and
  link checks, package-specific documentation gates, and repository-local
  contributor guidance.

### Changed

- Publish the module from its standalone `github.com/faustbrian/go-math` identity while preserving its documented API and behavior.

### Documentation

- Link the package README to package-owned documentation.

- Add immutable arbitrary-precision integer, rational, decimal, and binary
  float families.
- Add shared limits, rounding, conditions, deterministic codecs, numeric laws,
  conformance vectors, fuzzing, mutation checks, and benchmarks.
- Add the MIT license for source distribution and dependency review.
- Use the canonical `math:` prefix for exported sentinel error messages after
  migration from the former standalone repository.
- Harden decimal exponent, scaling, normalization, and rounding boundaries so
  malformed limits and extreme intermediate values fail without runaway work.
- Reject malformed deterministic binary frames at exact payload, header, sign,
  length, and exponent boundaries.
- Harden integer parsing, arithmetic preflights, random range limits, and root
  search boundaries against overflow and runaway work.
- Harden rational construction, powers, decimal expansion, parsing, and
  rounding at exact resource boundaries.
- Reject decimal digit input as soon as its configured budget is exhausted and
  reject repeated separators without attacker-sized allocation.
