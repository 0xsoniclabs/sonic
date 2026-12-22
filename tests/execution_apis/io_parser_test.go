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

// Taking a vector for speconly by mistake disables its comparison, which the
// conformance run would not notice.
func TestParseIOFile_ReportsTheSpecOnlyMarkerOnEveryVectorOfTheFile(t *testing.T) {
	const pair = `>> {"method":"eth_estimateGas"}` + "\n" + `<< {"result":"0x5316"}` + "\n"
	for comment, want := range map[string]bool{
		"// estimates a contract call":                   false,
		"// speconly: only checked for schema validity.": true,
	} {
		path := filepath.Join(t.TempDir(), "vector.io")
		require.NoError(t, os.WriteFile(path, []byte(comment+"\n"+pair+pair), 0600))
		vectors, err := ParseIOFile(path)
		require.NoError(t, err)
		require.Len(t, vectors, 2)
		require.Equal(t, want, vectors[0].SpecOnly)
		require.Equal(t, want, vectors[1].SpecOnly)
	}
}
