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

func TestIsUsedException_MatchesMethodsAndVectors(t *testing.T) {
	vectors := map[string][]TestVector{
		"eth_call": {{File: "x/eth_call/a.io"}, {File: "x/eth_call/a.io", Index: 1}},
	}
	tests := map[string]bool{
		"eth_call":            true,
		"eth_call/a.io":       true,
		"eth_call/a.io[1]":    true,
		"eth_call/*.io":       true,
		"eth_call/a.io[2]":    false,
		"eth_call/b.io":       false,
		"eth_getBalance":      false,
		"eth_getBalance/*":    false,
		"eth_getBalance/a.io": false,
	}
	for key, want := range tests {
		t.Run(key, func(t *testing.T) {
			require.Equal(t, want, isUsedException(key, vectors))
		})
	}
}

func TestUnusedExceptions_WithoutVectors_ReportsAllExceptions(t *testing.T) {
	unused := unusedExceptions(nil)
	require.Len(t, unused, len(exceptions))
	require.IsIncreasing(t, unused)
}

func TestDiscoverTestVectors_WithoutVectors_ReportsAnError(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "eth_call"), 0o700))
	_, err := DiscoverTestVectors(dir)
	require.ErrorContains(t, err, "no test vectors found")
}
