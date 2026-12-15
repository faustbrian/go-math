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
  file.

`make check`, `make ci` and the shared CI workflow run every module with
`GOWORK=off`. There this module builds against the go-math release named in
its `go.mod`; it checks the peers, not the checkout's go-math code. The root
module's differential test compares the checkout with the recorded results on
every run. After a peer upgrade, review the change and regenerate the recorded
results from the repository root:

```sh
(cd benchmarks/comparison && GOWORK=off go test . -run TestMaintainedPeerResults -update-peers)
go test -run '^$' -bench . -benchmem ./benchmarks/comparison/...
```

The benchmark command uses the repository's `go.work`, so the go-math case
measures the checked-out code.
