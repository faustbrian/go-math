# Performance

[Documentation index](README.md)

Exact arithmetic cost scales with operand size. Decimal exponent alignment,
division, powers, and roots can allocate substantially, so limits are part of
the API rather than an operational afterthought. Reuse immutable values and
contexts freely, but do not raise limits for untrusted input.

Run the bounded benchmark suite:

```sh
go test -run '^$' -bench '^Benchmark' -benchtime=100ms -benchmem \
  . ./bigfloat ./decimal ./encoding ./integer ./mathtest ./rational
```

The root suite compares with direct `math/big` operations. The `apd` and
`shopspring/decimal` comparisons live in the non-releasable
`benchmarks/comparison` module, which keeps those libraries out of the go-math
module graph:

```sh
go test -run '^$' -bench . -benchtime=100ms -benchmem ./benchmarks/comparison/...
```

Benchmark semantics are aligned where possible; different rounding or
representation contracts are identified in benchmark names.

The suite covers bounded powers, roots, division, rational normalization,
decimal expansion, formatting, binary-float square roots, and encoding
conversion. See the [recorded baseline](benchmark-baseline.md). Allocation
budgets are deterministic gates; wall-clock results are recorded but are not
used as noisy shared-runner assertions.
