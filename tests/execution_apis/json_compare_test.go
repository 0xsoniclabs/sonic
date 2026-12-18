// Copyright 2026 Sonic Operations Ltd
// This file is part of the Sonic Client
//
// Sonic is free software: you can redistribute it and/or modify
// it under the terms of the GNU Lesser General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// Sonic is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License
// along with Sonic. If not, see <http://www.gnu.org/licenses/>.

package execution_apis

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"
)

func TestCompareJSON_PreByzantiumRoot(t *testing.T) {
	const expectedReceipt = `{"result":{"blockNumber":"0x3","root":"0xaa","gasUsed":"0x5208"}}`

	tests := map[string]struct {
		expected       string
		actual         string
		byzantiumBlock *big.Int
		wantErr        string
	}{
		"missing root below byzantium is accepted": {
			expected:       expectedReceipt,
			actual:         `{"result":{"blockNumber":"0x3","status":"0x1","gasUsed":"0x5208"}}`,
			byzantiumBlock: big.NewInt(9),
		},
		"missing root at or above byzantium fails": {
			expected:       `{"result":{"blockNumber":"0x9","root":"0xaa"}}`,
			actual:         `{"result":{"blockNumber":"0x9","status":"0x1"}}`,
			byzantiumBlock: big.NewInt(9),
			wantErr:        `missing key "root"`,
		},
		"missing root without status fails": {
			expected:       expectedReceipt,
			actual:         `{"result":{"blockNumber":"0x3","gasUsed":"0x5208"}}`,
			byzantiumBlock: big.NewInt(9),
			wantErr:        `missing key "root"`,
		},
		"present root is still compared": {
			expected:       expectedReceipt,
			actual:         `{"result":{"blockNumber":"0x3","root":"0xbb","status":"0x1","gasUsed":"0x5208"}}`,
			byzantiumBlock: big.NewInt(9),
			wantErr:        "expected 0xaa, got 0xbb",
		},
		"other missing keys still fail": {
			expected:       expectedReceipt,
			actual:         `{"result":{"blockNumber":"0x3","status":"0x1"}}`,
			byzantiumBlock: big.NewInt(9),
			wantErr:        `missing key "gasUsed"`,
		},
		"without a configured byzantium block the tolerance is off": {
			expected: expectedReceipt,
			actual:   `{"result":{"blockNumber":"0x3","status":"0x1","gasUsed":"0x5208"}}`,
			wantErr:  `missing key "root"`,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := CompareJSONWithOptions(
				json.RawMessage(test.expected),
				json.RawMessage(test.actual),
				CompareOptions{ByzantiumBlock: test.byzantiumBlock},
			)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("expected match, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got none", test.wantErr)
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("expected error containing %q, got %v", test.wantErr, err)
			}
		})
	}
}

func TestCompareJSON_PoWDifficulty(t *testing.T) {
	const powBlock = `{"number":"0x1","parentHash":"0xaa","difficulty":"0x202c0"}`

	tests := map[string]struct {
		expected string
		actual   string
		wantErr  string
	}{
		"pow difficulty reported as zero is accepted": {
			expected: `{"result":` + powBlock + `}`,
			actual:   `{"result":{"number":"0x1","parentHash":"0xaa","difficulty":"0x0"}}`,
		},
		"pow difficulty reported as another value fails": {
			expected: `{"result":` + powBlock + `}`,
			actual:   `{"result":{"number":"0x1","parentHash":"0xaa","difficulty":"0x1"}}`,
			wantErr:  "expected 0x202c0, got 0x1",
		},
		"post-merge difficulty must match": {
			expected: `{"result":{"number":"0x1","parentHash":"0xaa","difficulty":"0x0"}}`,
			actual:   `{"result":{"number":"0x1","parentHash":"0xaa","difficulty":"0x1"}}`,
			wantErr:  "expected 0x0, got 0x1",
		},
		"difficulty outside a block is compared": {
			expected: `{"result":{"difficulty":"0x5"}}`,
			actual:   `{"result":{"difficulty":"0x0"}}`,
			wantErr:  "expected 0x5, got 0x0",
		},
		"missing difficulty still fails": {
			expected: `{"result":` + powBlock + `}`,
			actual:   `{"result":{"number":"0x1","parentHash":"0xaa"}}`,
			wantErr:  `missing key "difficulty"`,
		},
		"tolerance applies inside arrays": {
			expected: `{"result":[` + powBlock + `]}`,
			actual:   `{"result":[{"number":"0x1","parentHash":"0xaa","difficulty":"0x0"}]}`,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := CompareJSONWithOptions(json.RawMessage(test.expected), json.RawMessage(test.actual), CompareOptions{})
			checkCompareError(t, err, test.wantErr)
		})
	}
}

func TestCompareJSON_MissingHeaderFields(t *testing.T) {
	const expectedBlock = `{"result":{"number":"0x1","parentHash":"0xaa","parentBeaconBlockRoot":"0xbb","requestsHash":"0xcc","gasUsed":"0x0"}}`

	tests := map[string]struct {
		expected string
		actual   string
		wantErr  string
	}{
		"missing beacon root and requests hash are accepted": {
			expected: expectedBlock,
			actual:   `{"result":{"number":"0x1","parentHash":"0xaa","gasUsed":"0x0"}}`,
		},
		"present beacon root with a different value fails": {
			expected: expectedBlock,
			actual:   `{"result":{"number":"0x1","parentHash":"0xaa","parentBeaconBlockRoot":"0xdd","requestsHash":"0xcc","gasUsed":"0x0"}}`,
			wantErr:  "expected 0xbb, got 0xdd",
		},
		"other missing keys still fail": {
			expected: expectedBlock,
			actual:   `{"result":{"number":"0x1","parentHash":"0xaa"}}`,
			wantErr:  `missing key "gasUsed"`,
		},
		"missing beacon root outside a block fails": {
			expected: `{"result":{"parentBeaconBlockRoot":"0xbb"}}`,
			actual:   `{"result":{}}`,
			wantErr:  `missing key "parentBeaconBlockRoot"`,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := CompareJSONWithOptions(json.RawMessage(test.expected), json.RawMessage(test.actual), CompareOptions{})
			checkCompareError(t, err, test.wantErr)
		})
	}
}

// checkCompareError fails the test unless err is nil for an empty wantErr, or
// contains wantErr otherwise.
func checkCompareError(t *testing.T, err error, wantErr string) {
	t.Helper()
	if wantErr == "" {
		if err != nil {
			t.Fatalf("expected match, got %v", err)
		}
		return
	}
	if err == nil {
		t.Fatalf("expected error containing %q, got none", wantErr)
	}
	if !strings.Contains(err.Error(), wantErr) {
		t.Fatalf("expected error containing %q, got %v", wantErr, err)
	}
}

func TestCompareJSON_PreByzantiumReceiptsRoot(t *testing.T) {
	const expectedBlock = `{"result":{"number":"0x1","receiptsRoot":"0xaa","stateRoot":"0xcc"}}`

	tests := map[string]struct {
		expected       string
		actual         string
		byzantiumBlock *big.Int
		wantErr        string
	}{
		"a differing receipts root below byzantium is accepted": {
			expected:       expectedBlock,
			actual:         `{"result":{"number":"0x1","receiptsRoot":"0xbb","stateRoot":"0xcc"}}`,
			byzantiumBlock: big.NewInt(9),
		},
		"a differing receipts root at or above byzantium fails": {
			expected:       `{"result":{"number":"0x9","receiptsRoot":"0xaa"}}`,
			actual:         `{"result":{"number":"0x9","receiptsRoot":"0xbb"}}`,
			byzantiumBlock: big.NewInt(9),
			wantErr:        "expected 0xaa, got 0xbb",
		},
		"other fields of a pre-byzantium block are still compared": {
			expected:       expectedBlock,
			actual:         `{"result":{"number":"0x1","receiptsRoot":"0xbb","stateRoot":"0xdd"}}`,
			byzantiumBlock: big.NewInt(9),
			wantErr:        "at .result.stateRoot: expected 0xcc, got 0xdd",
		},
		"a missing receipts root still fails": {
			expected:       expectedBlock,
			actual:         `{"result":{"number":"0x1","stateRoot":"0xcc"}}`,
			byzantiumBlock: big.NewInt(9),
			wantErr:        `missing key "receiptsRoot"`,
		},
		"without a configured byzantium block the tolerance is off": {
			expected: expectedBlock,
			actual:   `{"result":{"number":"0x1","receiptsRoot":"0xbb","stateRoot":"0xcc"}}`,
			wantErr:  "expected 0xaa, got 0xbb",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := CompareJSONWithOptions(
				json.RawMessage(test.expected),
				json.RawMessage(test.actual),
				CompareOptions{ByzantiumBlock: test.byzantiumBlock},
			)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("expected match, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got none", test.wantErr)
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("expected error containing %q, got %v", test.wantErr, err)
			}
		})
	}
}

func TestCompareJSON_PreByzantiumRootInsideArray(t *testing.T) {
	// eth_getBlockReceipts returns an array of receipts; the tolerance must
	// apply to the objects nested in it as well.
	err := CompareJSONWithOptions(
		json.RawMessage(`{"result":[{"blockNumber":"0x1","root":"0xaa"}]}`),
		json.RawMessage(`{"result":[{"blockNumber":"0x1","status":"0x1"}]}`),
		CompareOptions{ByzantiumBlock: big.NewInt(9)},
	)
	if err != nil {
		t.Fatalf("expected match, got %v", err)
	}
}

func TestCompareJSON_IgnoredValues(t *testing.T) {
	opts := CompareOptions{
		IgnoredValues: map[string]string{
			".result.forkId":       "known divergence",
			".result.blobSchedule": "known divergence",
		},
	}

	tests := map[string]struct {
		expected string
		actual   string
		wantErr  string
		noMask   bool // compare without the IgnoredValues table
	}{
		"differing scalar value on a masked path is accepted": {
			expected: `{"result":{"forkId":"0xe272ecbe","chainId":"0x1"}}`,
			actual:   `{"result":{"forkId":"0xdeadbeef","chainId":"0x1"}}`,
		},
		"null instead of an object on a masked path is accepted": {
			expected: `{"result":{"blobSchedule":{"target":14,"max":21},"chainId":"0x1"}}`,
			actual:   `{"result":{"blobSchedule":null,"chainId":"0x1"}}`,
		},
		"an object instead of expected null on a masked path is accepted": {
			expected: `{"result":{"blobSchedule":null,"chainId":"0x1"}}`,
			actual:   `{"result":{"blobSchedule":{"anything":true},"chainId":"0x1"}}`,
		},
		"a masked key missing from the actual response still fails": {
			expected: `{"result":{"forkId":"0xe272ecbe","chainId":"0x1"}}`,
			actual:   `{"result":{"chainId":"0x1"}}`,
			wantErr:  `missing key "forkId"`,
		},
		"an unmasked sibling is still compared": {
			expected: `{"result":{"forkId":"0xe272ecbe","chainId":"0x1"}}`,
			actual:   `{"result":{"forkId":"0xdeadbeef","chainId":"0x2"}}`,
			wantErr:  "at .result.chainId",
		},
		"the same path is not masked without options": {
			expected: `{"result":{"forkId":"0xe272ecbe"}}`,
			actual:   `{"result":{"forkId":"0xdeadbeef"}}`,
			wantErr:  "at .result.forkId",
			noMask:   true,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			usedOpts := opts
			if test.noMask {
				usedOpts = CompareOptions{}
			}
			err := CompareJSONWithOptions(
				json.RawMessage(test.expected),
				json.RawMessage(test.actual),
				usedOpts,
			)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("expected match, got: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", test.wantErr, err)
			}
		})
	}
}
