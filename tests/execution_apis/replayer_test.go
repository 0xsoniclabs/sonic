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
	"math/big"
	"testing"

	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/stretchr/testify/require"
)

// The conformance run does not compare the values derived from the heights.
func TestUpgradeHeights_ReportsAnUpgradeWhereTheForksChange(t *testing.T) {
	config := *params.MergedTestChainConfig
	prague, osaka := uint64(20), uint64(40)
	config.PragueTime, config.OsakaTime = &prague, &osaka

	var blocks []*types.Block
	for number := range int64(5) { // blocks 1 to 5 at times 10 to 50
		blocks = append(blocks, types.NewBlockWithHeader(&types.Header{
			Number: big.NewInt(number + 1), Time: uint64(number+1) * 10,
		}))
	}

	sonic := opera.Upgrades{Berlin: true, London: true, Sonic: true}
	allegro, brio := sonic, sonic
	allegro.Allegro = true
	brio.Allegro, brio.Brio = true, true
	require.Equal(t, []opera.UpgradeHeight{
		opera.MakeUpgradeHeight(sonic, 0),
		opera.MakeUpgradeHeight(allegro, 2),
		opera.MakeUpgradeHeight(brio, 4),
	}, upgradeHeights(&config, blocks))
}
