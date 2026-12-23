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
)

const timeAndNonceDocument = `{
  "methods": [{
    "name": "eth_test",
    "result": {"schema": {
      "type": "object",
      "required": ["time"],
      "properties": {"nonce": {"type": "string", "pattern": "^0x"}}
    }}
  }]
}`

func TestCheckKnownFailure_AcceptsOnlyTheNamedDifference(t *testing.T) {
	schemas := loadSchemas(t, timeAndNonceDocument)

	const object = `{"result":{"time":"0x1","nonce":"0x2"}}`
	const other = `{"result":{"time":"0x1","nonce":"0x3"}}`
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
			expected: object, actual: failure, diff: difference{response: failure},
		},
		"another error message": {
			expected: object, actual: `{"error":{"code":-32000,"message":"header not found"}}`, diff: difference{response: failure},
			wantErr: "expected block not found, got header not found",
		},
		"another error code": {
			expected: object, actual: `{"error":{"code":-32001,"message":"block not found"}}`, diff: difference{response: failure},
			wantErr: "at .error.code",
		},
		"a result instead of the named error": {
			expected: object, actual: object, diff: difference{response: failure},
			wantErr: `missing key "error"`,
		},
		"the named result": {
			expected: object, actual: other, diff: difference{response: other},
		},
		"another result": {
			expected: object, actual: `{"result":{"time":"0x1","nonce":"0x4"}}`, diff: difference{response: other},
			wantErr: "at .result.nonce: expected 0x3, got 0x4",
		},
		"an error instead of the named result": {
			expected: object, actual: failure, diff: difference{response: other},
			wantErr: `missing key "result"`,
		},
		"no difference is named": {
			expected: object, actual: `{"result":{"nonce":"0x2"}}`,
			wantErr: "has to name either",
		},
		"two differences are named": {
			expected: object, actual: `{"result":{"nonce":"0x2"}}`,
			diff:    difference{missing: missingTime.missing, response: other},
			wantErr: "has to name either",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			vector := TestVector{Method: "eth_test", Response: json.RawMessage(test.expected)}
			err := CheckKnownFailure(schemas, vector, json.RawMessage(test.actual), CompareOptions{}, test.diff)
			checkError(t, err, test.wantErr)
		})
	}
}
