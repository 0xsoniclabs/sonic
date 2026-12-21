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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// testOpenRPCDocument describes one method whose result is a hex quantity, the
// shape the specification uses for eth_estimateGas and friends.
const testOpenRPCDocument = `{
  "openrpc": "1.2.4",
  "info": {"title": "test", "version": "0"},
  "methods": [
    {
      "name": "eth_estimateGas",
      "params": [],
      "result": {
        "name": "Gas used",
        "schema": {
          "title": "hex encoded unsigned integer",
          "type": "string",
          "pattern": "^0x(0|[1-9a-f][0-9a-f]*)$"
        }
      }
    }
  ]
}`

// loadSchemas loads the result schemas of an OpenRPC document given as a string.
func loadSchemas(t *testing.T, document string) (ResultSchemas, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "openrpc.json")
	require.NoError(t, os.WriteFile(path, []byte(document), 0600))
	return LoadResultSchemas(path)
}

func TestLoadResultSchemas_ValidatesAgainstTheMethodResultSchema(t *testing.T) {
	schemas, err := loadSchemas(t, testOpenRPCDocument)
	require.NoError(t, err)

	tests := map[string]struct {
		method  string
		result  string
		wantErr string
	}{
		"a valid result is accepted": {
			method: "eth_estimateGas",
			result: `"0x5270"`,
		},
		"a different valid result is accepted too": {
			method: "eth_estimateGas",
			result: `"0x5316"`,
		},
		"a malformed value of the right type is rejected": {
			method:  "eth_estimateGas",
			result:  `"5270"`,
			wantErr: "does not match the specification",
		},
		"a value of the wrong type is rejected": {
			method:  "eth_estimateGas",
			result:  `21104`,
			wantErr: "does not match the specification",
		},
		"an unknown method is reported rather than passed": {
			method:  "eth_unknownMethod",
			result:  `"0x1"`,
			wantErr: "no result schema for eth_unknownMethod",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := schemas.Validate(test.method, json.RawMessage(test.result))
			if test.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.wantErr)
		})
	}
}

func TestLoadResultSchemas_ReportsAnUnreadableDocument(t *testing.T) {
	_, err := LoadResultSchemas(filepath.Join(t.TempDir(), "missing.json"))
	require.ErrorContains(t, err, "reading the OpenRPC document")
	_, err = loadSchemas(t, "not json")
	require.ErrorContains(t, err, "parsing the OpenRPC document")
	_, err = loadSchemas(t, `{"openrpc":"1.2.4"}`)
	require.ErrorContains(t, err, "defines no methods")
}

// TestLoadResultSchemas_ReadsTheRealDocument pins the loader against the
// document the vectors come from, so a change of its shape is noticed here
// rather than as an unexplained conformance failure.
func TestLoadResultSchemas_ReadsTheRealDocument(t *testing.T) {
	if *executionAPIsDir == "" {
		t.Skip("no execution-apis repository configured")
	}
	path := filepath.Join(*executionAPIsDir, "openrpc.json")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("no OpenRPC document at %s", path)
	}

	schemas, err := LoadResultSchemas(path)
	require.NoError(t, err)

	// Every method carrying speconly vectors must be validatable, otherwise
	// those vectors would fail for the wrong reason.
	for _, method := range []string{
		"eth_estimateGas",
		"eth_createAccessList",
		"debug_traceBlockByNumber",
		"debug_traceBlockByHash",
		"debug_traceTransaction",
	} {
		require.Contains(t, schemas, method)
	}
	require.NoError(t, schemas.Validate("eth_estimateGas", json.RawMessage(`"0x5270"`)))
	require.Error(t, schemas.Validate("eth_estimateGas", json.RawMessage(`"5270"`)))
}
