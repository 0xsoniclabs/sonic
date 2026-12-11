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
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "vector.io")
			if err := os.WriteFile(path, []byte(test.content), 0600); err != nil {
				t.Fatalf("failed to write the test vector: %v", err)
			}

			vectors, err := ParseIOFile(path)
			if err != nil {
				t.Fatalf("failed to parse the test vector: %v", err)
			}
			if got, want := len(vectors), test.wantVectors; got != want {
				t.Fatalf("expected %d vectors, got %d", want, got)
			}
			for i, vector := range vectors {
				if got, want := vector.SpecOnly, test.wantSpecOnly; got != want {
					t.Errorf("vector %d: expected SpecOnly %t, got %t", i, want, got)
				}
			}
		})
	}
}

func TestParseIOFile_KeepsIgnoringCommentsAsData(t *testing.T) {
	// A comment must never be mistaken for a request or a response, whether or
	// not it carries the marker.
	content := "// speconly: client response is only checked for schema validity.\n" +
		"// >> {\"jsonrpc\":\"2.0\",\"id\":9,\"method\":\"eth_chainId\"}\n" +
		`>> {"jsonrpc":"2.0","id":1,"method":"eth_estimateGas","params":[]}` + "\n" +
		`<< {"jsonrpc":"2.0","id":1,"result":"0x5316"}` + "\n"

	path := filepath.Join(t.TempDir(), "vector.io")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("failed to write the test vector: %v", err)
	}

	vectors, err := ParseIOFile(path)
	if err != nil {
		t.Fatalf("failed to parse the test vector: %v", err)
	}
	if len(vectors) != 1 {
		t.Fatalf("expected 1 vector, got %d", len(vectors))
	}
	if got := vectors[0].Method; got != "eth_estimateGas" {
		t.Errorf("expected method eth_estimateGas, got %s", got)
	}
	if !vectors[0].SpecOnly {
		t.Error("expected the vector to be marked speconly")
	}
}
