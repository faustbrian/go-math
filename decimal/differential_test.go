package decimal_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	gomath "github.com/faustbrian/go-math"
	"github.com/faustbrian/go-math/decimal"
)

// maintainedPeerResult is one APD or Shopspring result recorded in
// testdata/maintained_peers.json. The benchmarks/comparison module recomputes
// every row with the live libraries, so go-math itself does not depend on them.
type maintainedPeerResult struct {
	Peer       string   `json:"peer"`
	Operation  string   `json:"operation"`
	Left       string   `json:"left"`
	Right      string   `json:"right,omitempty"`
	Scale      int32    `json:"scale,omitempty"`
	Value      string   `json:"value"`
	Conditions []string `json:"conditions,omitempty"`
}

func TestDecimalDifferentialAgainstAPDAndShopspring(t *testing.T) {
	t.Parallel()

	encoded, err := os.ReadFile(filepath.Join("testdata", "maintained_peers.json"))
	if err != nil {
		t.Fatal(err)
	}
	var results []maintainedPeerResult
	if err := json.Unmarshal(encoded, &results); err != nil {
		t.Fatal(err)
	}
	operation := decimal.Context{
		Precision: 12, MinExponent: -100, MaxExponent: 100,
		Rounding: decimal.HalfEven,
	}
	counts := map[string]int{}
	for _, result := range results {
		counts[result.Peer]++
		switch result.Peer {
		case "apd":
			checkAPDResult(t, operation, result)
		case "shopspring":
			checkShopspringResult(t, result)
		default:
			t.Fatalf("unknown peer %q", result.Peer)
		}
	}
	if counts["apd"] != 305 || counts["shopspring"] != 183 {
		t.Fatalf("maintained-peer comparisons = %v, want 305 APD and 183 Shopspring", counts)
	}
}

func checkAPDResult(t *testing.T, operation decimal.Context, want maintainedPeerResult) {
	t.Helper()
	left := decimal.MustParse(want.Left)
	var got decimal.Result
	var err error
	switch want.Operation {
	case "add":
		got, err = operation.Add(context.Background(), left, decimal.MustParse(want.Right))
	case "subtract":
		got, err = operation.Sub(context.Background(), left, decimal.MustParse(want.Right))
	case "multiply":
		got, err = operation.Mul(context.Background(), left, decimal.MustParse(want.Right))
	case "divide":
		got, err = operation.Quo(context.Background(), left, decimal.MustParse(want.Right))
	case "quantize":
		got, err = left.Quantize(context.Background(), want.Scale, decimal.HalfEven, gomath.DefaultLimits())
	default:
		t.Fatalf("unknown APD operation %q", want.Operation)
	}
	if err != nil {
		t.Fatalf("%s %s %s: %v", want.Operation, want.Left, want.Right, err)
	}
	if !got.Value.Equal(parsePeerValue(t, want.Value)) {
		t.Fatalf("%s mismatch for %s and %s (scale %d): got %s, apd %s",
			want.Operation, want.Left, want.Right, want.Scale, got.Value, want.Value)
	}
	if conditions := sharedConditions(want.Conditions); got.Conditions != conditions {
		t.Fatalf("%s conditions for %s and %s: got %s, apd %v",
			want.Operation, want.Left, want.Right, got.Conditions, want.Conditions)
	}
}

func checkShopspringResult(t *testing.T, want maintainedPeerResult) {
	t.Helper()
	left := decimal.MustParse(want.Left)
	right := decimal.MustParse(want.Right)
	var got decimal.Decimal
	var err error
	switch want.Operation {
	case "add":
		got, err = left.AddExact(context.Background(), right, gomath.DefaultLimits())
	case "multiply":
		got, err = left.MulExact(context.Background(), right, gomath.DefaultLimits())
	case "subtract":
		got, err = left.SubExact(context.Background(), right, gomath.DefaultLimits())
	default:
		t.Fatalf("unknown Shopspring operation %q", want.Operation)
	}
	if err != nil || got.BigRat().Cmp(parsePeerValue(t, want.Value).BigRat()) != 0 {
		t.Fatalf("shopspring %s mismatch for %s and %s: got %s, want %s, %v",
			want.Operation, want.Left, want.Right, got, want.Value, err)
	}
}

func parsePeerValue(t *testing.T, text string) decimal.Decimal {
	t.Helper()
	value, err := decimal.ParseWithOptions(text, decimal.ParseOptions{
		AllowLeadingZeros: true,
		Limits:            gomath.DefaultLimits(),
	})
	if err != nil {
		t.Fatalf("parse peer value %s: %v", text, err)
	}
	return value
}

func sharedConditions(names []string) gomath.Condition {
	result := gomath.Condition(0)
	for _, name := range names {
		switch name {
		case "rounded":
			result |= gomath.ConditionRounded
		case "inexact":
			result |= gomath.ConditionInexact
		}
	}
	return result
}
