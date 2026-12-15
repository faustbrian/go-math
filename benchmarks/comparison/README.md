# Math comparison benchmarks

This non-releasable module isolates comparison dependencies from the public
`github.com/faustbrian/go-math` module, so consumers do not inherit APD or
Shopspring in their module graph.

It holds two kinds of comparison:

- `benchmark_test.go` measures decimal addition in go-math, APD and
  Shopspring with matching inputs. The libraries' precision, trap and
  resource policies differ, as each benchmark's comment states.
- `differential_test.go` recomputes every APD and Shopspring result recorded
  in [`decimal/testdata/maintained_peers.json`](../../decimal/testdata/maintained_peers.json)
  and fails when the live libraries disagree. The root module's
  `TestDecimalDifferentialAgainstAPDAndShopspring` checks go-math against that
  file. After a peer upgrade, review the change and regenerate it with
  `go test ./benchmarks/comparison/... -run TestMaintainedPeerResults -update-peers`.

From the repository root, `go.work` builds this module against the local
go-math source. Run with:

```sh
go test ./benchmarks/comparison/...
go test -run '^$' -bench . -benchmem ./benchmarks/comparison/...
```
