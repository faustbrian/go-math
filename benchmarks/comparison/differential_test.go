package comparison_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/cockroachdb/apd/v3"
	shopspring "github.com/shopspring/decimal"
)

var updatePeers = flag.Bool("update-peers", false,
	"rewrite decimal/testdata/maintained_peers.json from APD and Shopspring")

// peersPath is the recorded peer results that the root module's
// TestDecimalDifferentialAgainstAPDAndShopspring checks go-math against.
var peersPath = filepath.Join("..", "..", "decimal", "testdata", "maintained_peers.json")

// peerResult is one recorded APD or Shopspring result. APD rows use the shared
// precision-12, half-even context; Shopspring rows are exact.
type peerResult struct {
	Peer       string   `json:"peer"`
	Operation  string   `json:"operation"`
	Left       string   `json:"left"`
	Right      string   `json:"right,omitempty"`
	Scale      int32    `json:"scale,omitempty"`
	Value      string   `json:"value"`
	Conditions []string `json:"conditions,omitempty"`
}

// TestMaintainedPeerResultsMatchAPDAndShopspring recomputes every recorded
// peer result with the live APD and Shopspring libraries, so the root
// module's differential test keeps checking go-math against what the peers
// actually return. Run with -update-peers after a peer upgrade.
func TestMaintainedPeerResultsMatchAPDAndShopspring(t *testing.T) {
	results := computePeerResults(t)
	encoded, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if *updatePeers {
		if err := os.WriteFile(peersPath, encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	recorded, err := os.ReadFile(peersPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(recorded, encoded) {
		t.Fatalf("%s differs from live APD and Shopspring results; review the change and rerun with -update-peers", peersPath)
	}
}

func computePeerResults(t *testing.T) []peerResult {
	t.Helper()
	context := apd.Context{
		Precision: 12, MinExponent: -100, MaxExponent: 100,
		Rounding: apd.RoundHalfEven,
		Traps:    0,
	}
	var results []peerResult
	for index := int64(-30); index <= 30; index++ {
		leftText := fmt.Sprintf("%d.%03d", index, (index*index+97)%1000)
		rightFraction := ((index*7+91)%100 + 100) % 100
		rightText := fmt.Sprintf("%d.%02d", index+31, rightFraction)
		left := mustAPD(t, leftText)
		right := mustAPD(t, rightText)

		for _, operation := range []string{"add", "subtract", "multiply", "divide"} {
			if operation == "divide" && right.IsZero() {
				continue
			}
			result := new(apd.Decimal)
			var conditions apd.Condition
			var err error
			switch operation {
			case "add":
				conditions, err = context.Add(result, left, right)
			case "subtract":
				conditions, err = context.Sub(result, left, right)
			case "multiply":
				conditions, err = context.Mul(result, left, right)
			case "divide":
				conditions, err = context.Quo(result, left, right)
			}
			if err != nil {
				t.Fatalf("apd %s %s %s: %v", operation, leftText, rightText, err)
			}
			results = append(results, peerResult{
				Peer: "apd", Operation: operation, Left: leftText, Right: rightText,
				Value: result.Text('f'), Conditions: sharedConditions(conditions),
			})
		}
		scale := int32((index+30)%5) - 2
		quantized := new(apd.Decimal)
		conditions, err := context.Quantize(quantized, left, -scale)
		if err != nil {
			t.Fatalf("apd quantize %s at scale %d: %v", leftText, scale, err)
		}
		results = append(results, peerResult{
			Peer: "apd", Operation: "quantize", Left: leftText, Scale: scale,
			Value: quantized.Text('f'), Conditions: sharedConditions(conditions),
		})

		shopLeft := shopspring.RequireFromString(leftText)
		shopRight := shopspring.RequireFromString(rightText)
		for _, exact := range []struct {
			operation string
			value     shopspring.Decimal
		}{
			{"add", shopLeft.Add(shopRight)},
			{"multiply", shopLeft.Mul(shopRight)},
			{"subtract", shopLeft.Sub(shopRight)},
		} {
			results = append(results, peerResult{
				Peer: "shopspring", Operation: exact.operation, Left: leftText, Right: rightText,
				Value: exact.value.String(),
			})
		}
	}
	return results
}

func mustAPD(t *testing.T, text string) *apd.Decimal {
	t.Helper()
	value, _, err := apd.NewFromString(text)
	if err != nil {
		t.Fatalf("parse %s: %v", text, err)
	}
	return value
}

// sharedConditions keeps the conditions go-math also reports.
func sharedConditions(conditions apd.Condition) []string {
	var shared []string
	if conditions.Rounded() {
		shared = append(shared, "rounded")
	}
	if conditions.Inexact() {
		shared = append(shared, "inexact")
	}
	return shared
}
