# Verification

[Documentation index](README.md)

`make check` and `make ci` run bounded local checks through the public pinned
verifier; `make ci` also validates repository and cohesion contracts.
`make check-full` explicitly selects full assurance, retaining architecture,
provenance, conformance, race, coverage, configured fuzz budgets, mutation,
consumer compatibility, benchmarks, API, docs, security and advisory NilAway
as applicable. It is not a substitute for the selected release rehearsal.
The existing native-security and root-release qualification jobs retain their
separate reviewed source verifiers and are not ordinary development prerequisites.

The test suite includes algebraic laws, direct `math/big` comparisons,
independent `apd` and `shopspring/decimal` comparisons, applicable General
Decimal Arithmetic vectors, serialization round trips, alias checks, fuzz
targets, and concurrent use. Official vector provenance is recorded under
`specification/gda`; the exact source pins, decision records, conformance
bindings, and monitored release authority are recorded in the
[specification matrix](../specification/README.md) and
[decision register](specification-decisions.md).

The GDA harness executes and exactly accounts for 3,547 applicable vectors and
1,542 explicit skips across addition, subtraction, multiplication, division,
quantization, and rounding files. Non-finite values, unsupported conditions,
and non-extended operand pre-rounding are outside the finite extended-decimal
contract. Any accounting drift fails the suite.

Mutation testing uses Gremlins v0.6.0 over every production package and requires
both 100% test efficacy and 100% mutant coverage. Provenance checks verify every
vendored vector checksum before the release gate proceeds.

The maintained-peer lane checks go-math against peer results recorded in
`decimal/testdata/maintained_peers.json`. The non-releasable
`benchmarks/comparison` module recomputes every recorded result with the live
APD and Shopspring libraries and fails when they differ, so go-math consumers
do not inherit either library. It evaluates 61 operand pairs. APD v3.2.3 contributes
305 value-and-shared-condition comparisons across add, subtract, multiply,
divide, and quantize. shopspring/decimal v1.4.0 contributes 183 exact-value
comparisons across add, subtract, and multiply. The resulting 488 comparisons
do not cover parsing grammar, non-finite values, signed zero, exponent edge
conditions, traps, serialization, defensive limits, cancellation, or corpus
skip classification. The exact evidence and gaps are machine-readable in
[`maintained-peers.json`](../specification/maintained-peers.json).

`golib specification check` validates the complete offline governance record.
`golib specification check --online` additionally verifies every reviewed
authority digest against its bounded HTTPS source.
