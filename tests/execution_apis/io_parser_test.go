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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseIOFile_ReportsTheSpecOnlyMarkerOnEveryVectorOfTheFile(t *testing.T) {
	const request = `>> {"jsonrpc":"2.0","id":1,"method":"eth_estimateGas","params":[]}`
	const response = `<< {"jsonrpc":"2.0","id":1,"result":"0x5316"}`

	tests := map[string]struct {
		content      string
		wantSpecOnly bool
		wantVectors  int
	}{
		"no comment at all": {
			content:     request + "\n" + response + "\n",
			wantVectors: 1,
		},
		"an unrelated comment": {
			content:     "// estimates a successful contract call\n" + request + "\n" + response + "\n",
			wantVectors: 1,
		},
		"the marker in the header": {
			content: "// estimates a successful contract call\n" +
				"// speconly: client response is only checked for schema validity.\n" +
				request + "\n" + response + "\n",
			wantSpecOnly: true,
			wantVectors:  1,
		},
		"the marker applies to every pair of the file": {
			content: "// speconly: client response is only checked for schema validity.\n" +
				request + "\n" + response + "\n" + request + "\n" + response + "\n",
			wantSpecOnly: true,
			wantVectors:  2,
		},
		"a commented-out request is not a request": {
			content: "// speconly: client response is only checked for schema validity.\n" +
				"// >> {\"jsonrpc\":\"2.0\",\"id\":9,\"method\":\"eth_chainId\"}\n" +
				request + "\n" + response + "\n",
			wantSpecOnly: true,
			wantVectors:  1,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "vector.io")
			require.NoError(t, os.WriteFile(path, []byte(test.content), 0600))

			vectors, err := ParseIOFile(path)
			require.NoError(t, err)
			require.Len(t, vectors, test.wantVectors)
			for _, vector := range vectors {
				require.Equal(t, "eth_estimateGas", vector.Method)
				require.Equal(t, test.wantSpecOnly, vector.SpecOnly)
			}
		})
	}
}
