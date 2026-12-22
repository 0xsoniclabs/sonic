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
	"testing"

	"github.com/stretchr/testify/require"
)

// checkError checks that err contains all wanted messages, or is nil if none is
// wanted.
func checkError(t *testing.T, err error, want ...string) {
	t.Helper()
	if len(want) == 0 {
		require.NoError(t, err)
	}
	for _, message := range want {
		require.ErrorContains(t, err, message)
	}
}

type compareTest struct {
	expected string // the "result" of the expected response
	actual   string // the "result" of the actual response
	wantErr  string // no error is expected if empty
}

func runCompareTests(t *testing.T, opts CompareOptions, tests map[string]compareTest) {
	t.Helper()
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := CompareJSON(
				json.RawMessage(`{"result":`+test.expected+`}`),
				json.RawMessage(`{"result":`+test.actual+`}`),
				opts,
			)
			if test.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.wantErr)
		})
	}
}

func TestCompareJSON_PreByzantiumBlocks(t *testing.T) {
	const receipt = `{"blockNumber":"0x3","root":"0xaa","gasUsed":"0x5208"}`
	const block = `{"number":"0x1","receiptsRoot":"0xaa","stateRoot":"0xcc"}`

	runCompareTests(t, CompareOptions{ByzantiumBlock: big.NewInt(9)}, map[string]compareTest{
		"missing root below byzantium is accepted": {
			expected: receipt,
			actual:   `{"blockNumber":"0x3","status":"0x1","gasUsed":"0x5208"}`,
		},
		"missing root inside an array is accepted": {
			expected: `[{"blockNumber":"0x1","root":"0xaa"}]`,
			actual:   `[{"blockNumber":"0x1","status":"0x1"}]`,
		},
		"missing root at byzantium fails": {
			expected: `{"blockNumber":"0x9","root":"0xaa"}`,
			actual:   `{"blockNumber":"0x9","status":"0x1"}`,
			wantErr:  `missing key "root"`,
		},
		"missing root without status fails": {
			expected: receipt,
			actual:   `{"blockNumber":"0x3","gasUsed":"0x5208"}`,
			wantErr:  `missing key "root"`,
		},
		"present root is still compared": {
			expected: receipt,
			actual:   `{"blockNumber":"0x3","root":"0xbb","status":"0x1","gasUsed":"0x5208"}`,
			wantErr:  "expected 0xaa, got 0xbb",
		},
		"other missing keys of a receipt still fail": {
			expected: receipt,
			actual:   `{"blockNumber":"0x3","status":"0x1"}`,
			wantErr:  `missing key "gasUsed"`,
		},
		"differing receipts root below byzantium is accepted": {
			expected: block,
			actual:   `{"number":"0x1","receiptsRoot":"0xbb","stateRoot":"0xcc"}`,
		},
		"differing receipts root at byzantium fails": {
			expected: `{"number":"0x9","receiptsRoot":"0xaa"}`,
			actual:   `{"number":"0x9","receiptsRoot":"0xbb"}`,
			wantErr:  "expected 0xaa, got 0xbb",
		},
		"other fields of a block are still compared": {
			expected: block,
			actual:   `{"number":"0x1","receiptsRoot":"0xbb","stateRoot":"0xdd"}`,
			wantErr:  "at .result.stateRoot: expected 0xcc, got 0xdd",
		},
		"missing receipts root still fails": {
			expected: block,
			actual:   `{"number":"0x1","stateRoot":"0xcc"}`,
			wantErr:  `missing key "receiptsRoot"`,
		},
	})
}

func TestCompareJSON_AcceptedDivergencesWithoutByzantiumBlock(t *testing.T) {
	const powBlock = `{"number":"0x1","parentHash":"0xaa","difficulty":"0x202c0"}`
	const pragueBlock = `{"number":"0x1","parentHash":"0xaa","parentBeaconBlockRoot":"0xbb","requestsHash":"0xcc","gasUsed":"0x0"}`

	runCompareTests(t, acceptedDivergences(), map[string]compareTest{
		"pre-byzantium receipts are not tolerated": {
			expected: `{"blockNumber":"0x3","root":"0xaa"}`,
			actual:   `{"blockNumber":"0x3","status":"0x1"}`,
			wantErr:  `missing key "root"`,
		},
		"pre-byzantium receipts roots are not tolerated": {
			expected: `{"number":"0x1","receiptsRoot":"0xaa"}`,
			actual:   `{"number":"0x1","receiptsRoot":"0xbb"}`,
			wantErr:  "expected 0xaa, got 0xbb",
		},
		"the path of an ignored value is exact": {
			expected: `{"forkId":"0xe272ecbe"}`,
			actual:   `{"forkId":"0xdeadbeef"}`,
			wantErr:  "at .result.forkId",
		},
		"pow difficulty reported as zero is accepted": {
			expected: powBlock,
			actual:   `{"number":"0x1","parentHash":"0xaa","difficulty":"0x0"}`,
		},
		"pow difficulty inside an array is accepted": {
			expected: `[` + powBlock + `]`,
			actual:   `[{"number":"0x1","parentHash":"0xaa","difficulty":"0x0"}]`,
		},
		"pow difficulty reported as another value fails": {
			expected: powBlock,
			actual:   `{"number":"0x1","parentHash":"0xaa","difficulty":"0x1"}`,
			wantErr:  "expected 0x202c0, got 0x1",
		},
		"post-merge difficulty must match": {
			expected: `{"number":"0x1","parentHash":"0xaa","difficulty":"0x0"}`,
			actual:   `{"number":"0x1","parentHash":"0xaa","difficulty":"0x1"}`,
			wantErr:  "expected 0x0, got 0x1",
		},
		"difficulty outside a block is compared": {
			expected: `{"difficulty":"0x5"}`,
			actual:   `{"difficulty":"0x0"}`,
			wantErr:  "expected 0x5, got 0x0",
		},
		"missing difficulty fails": {
			expected: powBlock,
			actual:   `{"number":"0x1","parentHash":"0xaa"}`,
			wantErr:  `missing key "difficulty"`,
		},
		"missing beacon root and requests hash are accepted": {
			expected: pragueBlock,
			actual:   `{"number":"0x1","parentHash":"0xaa","gasUsed":"0x0"}`,
		},
		"differing beacon root fails": {
			expected: pragueBlock,
			actual:   `{"number":"0x1","parentHash":"0xaa","parentBeaconBlockRoot":"0xdd","gasUsed":"0x0"}`,
			wantErr:  "expected 0xbb, got 0xdd",
		},
		"differing requests hash fails": {
			expected: pragueBlock,
			actual:   `{"number":"0x1","parentHash":"0xaa","requestsHash":"0xdd","gasUsed":"0x0"}`,
			wantErr:  "expected 0xcc, got 0xdd",
		},
		"other missing keys of a block fail": {
			expected: pragueBlock,
			actual:   `{"number":"0x1","parentHash":"0xaa"}`,
			wantErr:  `missing key "gasUsed"`,
		},
		"differing blob gas of a block is accepted": {
			expected: `{"number":"0x1","parentHash":"0xaa","blobGasUsed":"0x20000"}`,
			actual:   `{"number":"0x1","parentHash":"0xaa","blobGasUsed":"0x0"}`,
		},
		"missing blob gas of a block fails": {
			expected: `{"number":"0x1","parentHash":"0xaa","blobGasUsed":"0x20000"}`,
			actual:   `{"number":"0x1","parentHash":"0xaa"}`,
			wantErr:  `missing key "blobGasUsed"`,
		},
		"differing blob gas of a receipt fails": {
			expected: `{"blockNumber":"0x1","blobGasUsed":"0x20000"}`,
			actual:   `{"blockNumber":"0x1","blobGasUsed":"0x1"}`,
			wantErr:  "at .result.blobGasUsed",
		},
		"missing beacon root outside a block fails": {
			expected: `{"parentBeaconBlockRoot":"0xbb"}`,
			actual:   `{}`,
			wantErr:  `missing key "parentBeaconBlockRoot"`,
		},
	})
}

func TestCompareJSON_IgnoredValues(t *testing.T) {
	opts := CompareOptions{IgnoredValues: map[string]string{
		".result.forkId":       "known divergence",
		".result.blobSchedule": "known divergence",
	}}
	runCompareTests(t, opts, map[string]compareTest{
		"differing scalar is accepted": {
			expected: `{"forkId":"0xe272ecbe","chainId":"0x1"}`,
			actual:   `{"forkId":"0xdeadbeef","chainId":"0x1"}`,
		},
		"null instead of an object is accepted": {
			expected: `{"blobSchedule":{"target":14,"max":21},"chainId":"0x1"}`,
			actual:   `{"blobSchedule":null,"chainId":"0x1"}`,
		},
		"an object instead of null is accepted": {
			expected: `{"blobSchedule":null,"chainId":"0x1"}`,
			actual:   `{"blobSchedule":{"anything":true},"chainId":"0x1"}`,
		},
		"missing key still fails": {
			expected: `{"forkId":"0xe272ecbe","chainId":"0x1"}`,
			actual:   `{"chainId":"0x1"}`,
			wantErr:  `missing key "forkId"`,
		},
		"sibling is still compared": {
			expected: `{"forkId":"0xe272ecbe","chainId":"0x1"}`,
			actual:   `{"forkId":"0xdeadbeef","chainId":"0x2"}`,
			wantErr:  "at .result.chainId",
		},
	})
}
