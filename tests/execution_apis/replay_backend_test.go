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

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/stretchr/testify/require"
)

// The vectors that depend on the VM configuration are speconly, so the conformance
// run would not notice a wrong one.
func TestReplayBackend_GetEVM_UsesEthereumSemanticsAndTheCallersOptions(t *testing.T) {
	recorded := map[uint64]*types.Block{
		1: types.NewBlockWithHeader(&types.Header{Difficulty: big.NewInt(0x2000)}),
		2: types.NewBlockWithHeader(&types.Header{Difficulty: new(big.Int)}),
	}
	backend := &replayBackend{
		store:       &recordedChainStore{recorded: recorded, latest: 2},
		chainConfig: params.MergedTestChainConfig,
	}
	vmConfig := opera.GetVmConfig(opera.FakeNetRules(opera.GetSonicUpgrades()))
	require.True(t, vmConfig.ChargeExcessGas, "the test would be vacuous otherwise")
	vmConfig.Tracer = &tracing.Hooks{}
	vmConfig.NoBaseFee = true

	for name, test := range map[string]struct {
		number    int64
		postMerge bool
	}{
		"pre-merge":             {number: 1, postMerge: false},
		"post-merge":            {number: 2, postMerge: true},
		"simulated on the head": {number: 3, postMerge: true},
	} {
		t.Run(name, func(t *testing.T) {
			header := &evmcore.EvmHeader{Number: big.NewInt(test.number)}
			given := evmcore.NewEVMBlockContext(header, nil, nil)
			evm, _, err := backend.GetEVM(t.Context(), nil, header, &vmConfig, &given)
			require.NoError(t, err)
			require.Equal(t, test.postMerge, evm.Context.Random != nil)
			require.Nil(t, given.Random, "the given context must not be modified")
			require.False(t, evm.Config.ChargeExcessGas)
			require.Same(t, vmConfig.Tracer, evm.Config.Tracer)
			require.True(t, evm.Config.NoBaseFee)
		})
	}
}
