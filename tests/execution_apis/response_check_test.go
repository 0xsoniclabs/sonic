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
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// testOpenRPCDocument describes one method whose result is a hex quantity, the
// shape the specification uses for eth_estimateGas and friends.
const testOpenRPCDocument = `{
  "methods": [
    {
      "name": "eth_estimateGas",
      "result": {
        "schema": {
          "type": "string",
          "pattern": "^0x(0|[1-9a-f][0-9a-f]*)$"
        }
      }
    }
  ]
}`

// loadSchemas loads the result schemas of an OpenRPC document given as a string.
func loadSchemas(t *testing.T, document string) ResultSchemas {
	t.Helper()
	path := filepath.Join(t.TempDir(), "openrpc.json")
	require.NoError(t, os.WriteFile(path, []byte(document), 0600))
	schemas, err := LoadResultSchemas(path)
	require.NoError(t, err)
	return schemas
}

func TestCheckResponse_ValidatesAndCompares(t *testing.T) {
	schemas := loadSchemas(t, testOpenRPCDocument)

	const recordedResult = `{"jsonrpc":"2.0","id":1,"result":"0x5316"}`
	const recordedError = `{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"some error"}}`

	tests := map[string]struct {
		method   string // eth_estimateGas if empty
		expected string
		actual   string
		specOnly bool
		opts     CompareOptions
		wantErrs []string
	}{
		"the recorded result is accepted": {
			expected: recordedResult,
			actual:   recordedResult,
		},
		"a valid but differing result is compared and rejected": {
			expected: recordedResult,
			actual:   `{"jsonrpc":"2.0","id":1,"result":"0x5270"}`,
			wantErrs: []string{".result"},
		},
		"a valid but differing result is accepted when speconly": {
			expected: recordedResult,
			actual:   `{"jsonrpc":"2.0","id":1,"result":"0x5270"}`,
			specOnly: true,
		},
		"an invalid result is rejected even when speconly": {
			expected: recordedResult,
			actual:   `{"jsonrpc":"2.0","id":1,"result":"5270"}`,
			specOnly: true,
			wantErrs: []string{"does not match the specification"},
		},
		"a result that is both invalid and differing reports both": {
			expected: recordedResult,
			actual:   `{"jsonrpc":"2.0","id":1,"result":"5270"}`,
			wantErrs: []string{"does not match the specification", ".result"},
		},
		"an ignored value is still validated": {
			// The mask stops the comparison; the specification still applies.
			expected: recordedResult,
			actual:   `{"jsonrpc":"2.0","id":1,"result":"5270"}`,
			opts:     CompareOptions{IgnoredValues: map[string]string{".result": "accepted divergence"}},
			wantErrs: []string{"does not match the specification"},
		},
		"an ignored value that is valid is accepted": {
			expected: recordedResult,
			actual:   `{"jsonrpc":"2.0","id":1,"result":"0x5270"}`,
			opts:     CompareOptions{IgnoredValues: map[string]string{".result": "accepted divergence"}},
		},
		"an error where a result is expected fails": {
			expected: recordedResult,
			actual:   recordedError,
			wantErrs: []string{"expected a result"},
		},
		"a response with neither a result nor an error fails": {
			expected: recordedResult,
			actual:   `{"jsonrpc":"2.0","id":1}`,
			wantErrs: []string{"expected a result"},
		},
		"a method without a schema is reported": {
			method:   "eth_unknownMethod",
			expected: recordedResult,
			actual:   recordedResult,
			wantErrs: []string{"no result schema for eth_unknownMethod"},
		},
		"a recorded error is compared, and a matching one passes": {
			expected: recordedError,
			actual:   recordedError,
		},
		"a recorded error is compared, and a differing one fails": {
			expected: recordedError,
			actual:   `{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"another error"}}`,
			wantErrs: []string{".error.message"},
		},
		"a result where an error is expected fails": {
			expected: recordedError,
			actual:   recordedResult,
			wantErrs: []string{`missing key "error"`},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			vector := TestVector{
				Method:   cmp.Or(test.method, "eth_estimateGas"),
				Response: json.RawMessage(test.expected),
				SpecOnly: test.specOnly,
			}

			err := CheckResponse(schemas, vector, json.RawMessage(test.actual), test.opts)
			checkError(t, err, test.wantErrs...)
		})
	}
}

// strictObjectDocument describes a method whose result is a closed object, the
// shape eth_config has: every member is required and nothing else is allowed.
const strictObjectDocument = `{
  "methods": [
    {
      "name": "eth_config",
      "result": {
        "schema": {
          "type": "object",
          "additionalProperties": false,
          "required": ["current"],
          "properties": {
            "current": {
              "type": "object",
              "additionalProperties": false,
              "required": ["chainId"],
              "properties": {
                "chainId": {"type": "string", "pattern": "^0x(0|[1-9a-f][0-9a-f]*)$"}
              }
            }
          }
        }
      }
    }
  ]
}`

func TestCheckResponse_ValidatesTheResponseWithoutItsSpecExtensions(t *testing.T) {
	schemas := loadSchemas(t, strictObjectDocument)

	const recorded = `{"jsonrpc":"2.0","id":1,"result":{"current":{"chainId":"0x1"}}}`
	const withExtension = `{"jsonrpc":"2.0","id":1,"result":{"current":{"chainId":"0x1","blockHeight":"0x5"}}}`
	extension := map[string]string{".result.current.blockHeight": "Sonic activates upgrades by block"}

	tests := map[string]struct {
		expected string // recorded if empty
		actual   string
		opts     CompareOptions
		wantErrs []string
	}{
		"an extension not declared fails the validation": {
			actual:   withExtension,
			wantErrs: []string{"additionalProperties", "blockHeight"},
		},
		"a declared extension is accepted": {
			actual: withExtension,
			opts:   CompareOptions{SpecExtensions: extension},
		},
		"declaring an extension does not weaken the rest of the response": {
			actual:   `{"jsonrpc":"2.0","id":1,"result":{"current":{"chainId":"1","blockHeight":"0x5"}}}`,
			opts:     CompareOptions{SpecExtensions: extension},
			wantErrs: []string{"does not match the specification"},
		},
		"a declared extension absent from the response changes nothing": {
			actual: recorded,
			opts:   CompareOptions{SpecExtensions: extension},
		},
		"a recorded extension is still compared": {
			expected: withExtension,
			actual:   `{"jsonrpc":"2.0","id":1,"result":{"current":{"chainId":"0x1","blockHeight":"0x6"}}}`,
			opts:     CompareOptions{SpecExtensions: extension},
			wantErrs: []string{"at .result.current.blockHeight: expected 0x5, got 0x6"},
		},
		"a path that does not name a result field is reported": {
			actual:   recorded,
			opts:     CompareOptions{SpecExtensions: map[string]string{".current.blockHeight": "misspelled"}},
			wantErrs: []string{"does not name a field of a result"},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			vector := TestVector{
				Method:   "eth_config",
				Response: json.RawMessage(cmp.Or(test.expected, recorded)),
			}

			err := CheckResponse(schemas, vector, json.RawMessage(test.actual), test.opts)
			checkError(t, err, test.wantErrs...)
		})
	}
}
