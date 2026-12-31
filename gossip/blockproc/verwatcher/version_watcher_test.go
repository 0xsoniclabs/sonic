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

package verwatcher

import (
	"testing"

	"github.com/Fantom-foundation/lachesis-base/kvdb/memorydb"
	"github.com/stretchr/testify/require"
)

func TestVersionWatcher_Pause_StopsOnlyOutdatedReleases(t *testing.T) {
	tests := map[string]struct {
		have      versionNumber
		isRelease bool
		wantError bool
	}{
		"older release":   {have: 1, isRelease: true, wantError: true},
		"same release":    {have: 2, isRelease: true},
		"newer release":   {have: 3, isRelease: true},
		"unknown release": {},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			store := NewStore(memorydb.New())
			store.SetNetworkVersion(2)
			watcher := New(store)
			watcher.have, watcher.isRelease = test.have, test.isRelease
			if test.wantError {
				require.ErrorContains(t, watcher.Pause(), "Please upgrade your node")
			} else {
				require.NoError(t, watcher.Pause())
			}
		})
	}
}
