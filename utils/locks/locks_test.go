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

package locks

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWithLock_HoldsLockOnlyWhileRunning(t *testing.T) {
	tests := map[string]struct{ panicValue any }{
		"return": {panicValue: nil},
		"panic":  {panicValue: "failed"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			held := false
			func() {
				defer func() { require.Equal(t, test.panicValue, recover()) }()
				WithLock(&mu, func() {
					held = !mu.TryLock()
					if test.panicValue != nil {
						panic(test.panicValue)
					}
				})
			}()
			require.True(t, held)
			require.True(t, mu.TryLock())
		})
	}
}
