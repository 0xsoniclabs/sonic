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
	"testing"

	"github.com/stretchr/testify/require"
)

const timeAndNonceDocument = `{
  "openrpc": "1.2.4",
  "info": {"title": "test", "version": "0"},
  "methods": [{
    "name": "eth_test",
    "params": [],
    "result": {"name": "Result", "schema": {
      "type": "object",
      "required": ["time"],
      "properties": {"nonce": {"type": "string", "pattern": "^0x"}}
    }}
  }]
}`

func TestCheckKnownFailure_AcceptsOnlyTheNamedDifference(t *testing.T) {
	schemas, err := LoadResultSchemas(writeOpenRPCDocument(t, timeAndNonceDocument))
	require.NoError(t, err)

	const object = `{"result":{"time":"0x1","nonce":"0x2"}}`
	const list = `{"result":{"time":"0x1","txs":[{"time":"0x1","nonce":"0x2"},{"time":"0x1","nonce":"0x3"}]}}`
	const failure = `{"error":{"code":-32000,"message":"block not found"}}`
	missingTime := difference{missing: []string{".result.time"}}
	missingTimes := difference{missing: []string{".result.txs.*.time"}}

	tests := map[string]struct {
		expected string
		actual   string
		diff     difference
		wantErr  string
	}{
		"the named key is missing": {
			expected: object, actual: `{"result":{"nonce":"0x2"}}`, diff: missingTime,
		},
		"another value differs": {
			expected: object, actual: `{"result":{"nonce":"0x3"}}`, diff: missingTime,
			wantErr: "at .result.nonce: expected 0x2, got 0x3",
		},
		"another value is invalid": {
			expected: object, actual: `{"result":{"nonce":"2"}}`, diff: missingTime,
			wantErr: "does not match the specification",
		},
		"another key is missing": {
			expected: object, actual: `{"result":{}}`, diff: missingTime,
			wantErr: `missing key "nonce"`,
		},
		"the named key is reported": {
			expected: object, actual: `{"result":{"time":"0x9","nonce":"0x2"}}`, diff: missingTime,
			wantErr: ".result.time is listed as missing, but is reported",
		},
		"the named key is not recorded": {
			expected: object, actual: `{"result":{"nonce":"0x2"}}`,
			diff:    difference{missing: []string{".result.typo"}},
			wantErr: "names no recorded key",
		},
		"an error is reported instead of a missing key": {
			expected: object, actual: failure, diff: missingTime,
			wantErr: "names no recorded key",
		},
		"the named key is missing in every element": {
			expected: list, actual: `{"result":{"time":"0x1","txs":[{"nonce":"0x2"},{"nonce":"0x3"}]}}`, diff: missingTimes,
		},
		"the named key is missing in some elements": {
			expected: list, actual: `{"result":{"time":"0x1","txs":[{"nonce":"0x2"},{"time":"0x1","nonce":"0x3"}]}}`, diff: missingTimes,
			wantErr: "is reported in 1 place(s)",
		},
		"an element is missing": {
			expected: list, actual: `{"result":{"time":"0x1","txs":[{"nonce":"0x2"}]}}`, diff: missingTimes,
			wantErr: "array length mismatch",
		},
		"the named error": {
			expected: object, actual: failure, diff: difference{err: "block not found"},
		},
		"another error": {
			expected: object, actual: failure, diff: difference{err: "header not found"},
			wantErr: `got "block not found"`,
		},
		"a result instead of the named error": {
			expected: object, actual: `{"result":"0x1"}`, diff: difference{err: "block not found"},
			wantErr: "got the result 0x1",
		},
		"the named result": {
			expected: `{"result":"0x1"}`, actual: `{"result":"0x2"}`, diff: difference{result: "0x2"},
		},
		"another result": {
			expected: `{"result":"0x1"}`, actual: `{"result":"0x3"}`, diff: difference{result: "0x2"},
			wantErr: "expected the result 0x2, got 0x3",
		},
		"an error instead of the named result": {
			expected: `{"result":"0x1"}`, actual: failure, diff: difference{result: "0x2"},
			wantErr: "got the error",
		},
		"no difference is named": {
			expected: object, actual: `{"result":{"nonce":"0x2"}}`,
			wantErr: "names no difference",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			vector := TestVector{Method: "eth_test", Response: json.RawMessage(test.expected)}
			err := CheckKnownFailure(schemas, vector, json.RawMessage(test.actual), CompareOptions{}, test.diff)
			if test.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.wantErr)
		})
	}
}

func TestExceptions_ExactlyTheKnownFailuresNameOneDifference(t *testing.T) {
	for key, e := range exceptions {
		named := 0
		for _, isSet := range []bool{len(e.diff.missing) > 0, e.diff.result != "", e.diff.err != ""} {
			if isSet {
				named++
			}
		}
		want := 0
		if e.kind == knownFailure {
			want = 1
		}
		require.Equal(t, want, named, key)
	}
}

func TestAcceptedDivergences_CompareReportedHeaderFields(t *testing.T) {
	// Sonic leaves these fields out by design. If it reports them, the values
	// have to match.
	for _, field := range []string{"parentBeaconBlockRoot", "requestsHash"} {
		t.Run(field, func(t *testing.T) {
			block := func(extra string) json.RawMessage {
				return json.RawMessage(`{"result":{"number":"0x1","parentHash":"0x2"` + extra + `}}`)
			}
			expected := block(`,"` + field + `":"0xaa"`)
			require.NoError(t, CompareJSONWithOptions(expected, block(""), acceptedDivergences()))
			err := CompareJSONWithOptions(expected, block(`,"`+field+`":"0xbb"`), acceptedDivergences())
			require.ErrorContains(t, err, "expected 0xaa, got 0xbb")
		})
	}
}
