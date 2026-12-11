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
	"strings"
	"testing"
)

func TestCheckResponse_ValidatesAndCompares(t *testing.T) {
	schemas, err := LoadResultSchemas(writeOpenRPCDocument(t, testOpenRPCDocument))
	if err != nil {
		t.Fatalf("failed to load the result schemas: %v", err)
	}

	const recordedResult = `{"jsonrpc":"2.0","id":1,"result":"0x5316"}`
	const recordedError = `{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"some error"}}`

	tests := map[string]struct {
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
			wantErrs: []string{"expected a result, got error"},
		},
		"a response with neither a result nor an error fails": {
			expected: recordedResult,
			actual:   `{"jsonrpc":"2.0","id":1}`,
			wantErrs: []string{"neither a result nor an error"},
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
				Method:   "eth_estimateGas",
				Response: json.RawMessage(test.expected),
				SpecOnly: test.specOnly,
			}

			err := CheckResponse(schemas, vector, json.RawMessage(test.actual), test.opts)
			if len(test.wantErrs) == 0 {
				if err != nil {
					t.Fatalf("expected the response to be accepted, got: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected an error containing %q, got none", test.wantErrs)
			}
			for _, want := range test.wantErrs {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected an error containing %q, got: %v", want, err)
				}
			}
		})
	}
}

func TestCheckResponse_ReportsAMethodWithoutASchema(t *testing.T) {
	schemas, err := LoadResultSchemas(writeOpenRPCDocument(t, testOpenRPCDocument))
	if err != nil {
		t.Fatalf("failed to load the result schemas: %v", err)
	}

	vector := TestVector{
		Method:   "eth_unknownMethod",
		Response: json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":"0x1"}`),
	}

	err = CheckResponse(schemas, vector, json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":"0x1"}`), CompareOptions{})
	if err == nil || !strings.Contains(err.Error(), "no result schema for eth_unknownMethod") {
		t.Fatalf("expected the missing schema to be reported, got: %v", err)
	}
}

// strictObjectDocument describes a method whose result is a closed object, the
// shape eth_config has: every member is required and nothing else is allowed.
const strictObjectDocument = `{
  "openrpc": "1.2.4",
  "info": {"title": "test", "version": "0"},
  "methods": [
    {
      "name": "eth_config",
      "params": [],
      "result": {
        "name": "Configuration",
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
	schemas, err := LoadResultSchemas(writeOpenRPCDocument(t, strictObjectDocument))
	if err != nil {
		t.Fatalf("failed to load the result schemas: %v", err)
	}

	const recorded = `{"jsonrpc":"2.0","id":1,"result":{"current":{"chainId":"0x1"}}}`
	const withExtension = `{"jsonrpc":"2.0","id":1,"result":{"current":{"chainId":"0x1","blockHeight":"0x5"}}}`
	extension := map[string]string{".result.current.blockHeight": "Sonic activates upgrades by block"}

	tests := map[string]struct {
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
				Response: json.RawMessage(recorded),
			}

			err := CheckResponse(schemas, vector, json.RawMessage(test.actual), test.opts)
			if len(test.wantErrs) == 0 {
				if err != nil {
					t.Fatalf("expected the response to be accepted, got: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected an error containing %q, got none", test.wantErrs)
			}
			for _, want := range test.wantErrs {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected an error containing %q, got: %v", want, err)
				}
			}
		})
	}
}

func TestCheckResponse_KeepsTheExtensionInTheComparedResponse(t *testing.T) {
	// The extension is removed for the validation only: a vector that records a
	// value for it must still be compared against it.
	schemas, err := LoadResultSchemas(writeOpenRPCDocument(t, strictObjectDocument))
	if err != nil {
		t.Fatalf("failed to load the result schemas: %v", err)
	}

	vector := TestVector{
		Method:   "eth_config",
		Response: json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":{"current":{"chainId":"0x1","blockHeight":"0x5"}}}`),
	}
	opts := CompareOptions{SpecExtensions: map[string]string{".result.current.blockHeight": "Sonic activates upgrades by block"}}

	actual := json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":{"current":{"chainId":"0x1","blockHeight":"0x6"}}}`)
	err = CheckResponse(schemas, vector, actual, opts)
	if err == nil || !strings.Contains(err.Error(), ".result.current.blockHeight") {
		t.Fatalf("expected the extension to be compared, got: %v", err)
	}
}
