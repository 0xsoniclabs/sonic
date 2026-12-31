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

package netrules_test

import (
	"errors"
	"math"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm/runtime"
	"github.com/ethereum/go-ethereum/params"
	"github.com/stretchr/testify/require"

	"github.com/0xsoniclabs/sonic/gossip/blockproc/netrules"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/proxy"
	"github.com/0xsoniclabs/sonic/opera"
)

// newState returns an in-memory state holding the NetworkRules code at its address.
func newState(t *testing.T) *state.StateDB {
	sdb, err := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	require.NoError(t, err)
	sdb.SetCode(netrules.GetAddress(), netrules.GetCode(), tracing.CodeChangeGenesis)
	return sdb
}

// call runs a NetworkRules method over the given state and returns its unpacked
// outputs; a revert surfaces as an error.
func call(t *testing.T, sdb *state.StateDB, method string, args ...any) ([]any, error) {
	parsed, err := netrules.NetworkRulesMetaData.GetAbi()
	require.NoError(t, err)
	input, err := parsed.Pack(method, args...)
	require.NoError(t, err)
	out, _, err := runtime.Call(netrules.GetAddress(), input, &runtime.Config{State: sdb})
	if err != nil {
		return nil, err
	}
	return parsed.Unpack(method, out)
}

func TestEncode_FailsForARuleThatDoesNotFitInItsField(t *testing.T) {
	tests := map[string]struct {
		value *big.Int
		fits  bool
	}{
		"largest 256-bit value": {value: common.MaxHash.Big(), fits: true},
		"beyond 256 bits":       {value: new(big.Int).Lsh(big.NewInt(1), 256), fits: false},
		"negative":              {value: big.NewInt(-1), fits: false},
		"not set":               {value: nil, fits: false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			rules := opera.FakeNetRules(opera.GetCantoUpgrades())
			rules.Economy.MinGasPrice = test.value
			_, err := netrules.Encode(rules)
			require.Equal(t, test.fits, err == nil)
		})
	}
}

func TestInitialStorage_StoresEachRuleInItsOwnField(t *testing.T) {
	// Each rule holds its field index, so swapping two fields changes the storage.
	r := opera.Rules{
		Dag:     opera.DagRules{MaxParents: 2, MaxFreeParents: 3, MaxExtraData: 4},
		Emitter: opera.EmitterRules{Interval: 5, StallThreshold: 6, StalledInterval: 7},
		Epochs:  opera.EpochsRules{MaxEpochGas: 8, MaxEpochDuration: 9},
		Blocks:  opera.BlocksRules{MaxBlockGas: 10, MaxEmptyBlockSkipPeriod: 11},
		Economy: opera.EconomyRules{
			BlockMissedSlack: 12, MinGasPrice: big.NewInt(13), MinBaseFee: big.NewInt(14),
			Gas:           opera.GasRules{MaxEventGas: 15, EventGas: 16, ParentGas: 17, ExtraDataGas: 18, BlockVotesBaseGas: 19, BlockVoteGas: 20, EpochVoteGas: 21, MisbehaviourProofGas: 22},
			ShortGasPower: opera.GasPowerRules{AllocPerSec: 23, MaxAllocPeriod: 24, StartupAllocPeriod: 25, MinStartupGas: 26},
			LongGasPower:  opera.GasPowerRules{AllocPerSec: 27, MaxAllocPeriod: 28, StartupAllocPeriod: 29, MinStartupGas: 30},
		},
		Upgrades: opera.Upgrades{Sonic: true, Allegro: true, GasSubsidies: true, TransactionPriorities: true, AccountFreeze: true},
	}
	want := map[common.Hash]common.Hash{
		netrules.SlotFor(netrules.FieldHardFork): common.BigToHash(big.NewInt(int64(netrules.HardForkAllegro))),
		netrules.SlotFor(netrules.FieldFeatures): common.BigToHash(new(big.Int).SetUint64(netrules.FeatureGasSubsidies | netrules.FeatureTransactionPriorities | netrules.FeatureAccountFreeze)),
	}
	for i := netrules.FieldFeatures + 1; i < netrules.FieldCount; i++ {
		want[netrules.SlotFor(i)] = common.BigToHash(new(big.Int).SetUint64(i))
	}
	got, err := netrules.InitialStorage(r)
	require.NoError(t, err)
	require.Equal(t, want, got)
}

func TestInitialStorage_ProjectsTheUpgradesOntoTheHardForkLadder(t *testing.T) {
	want := netrules.HardForkSonic
	for name, upgrades := range opera.GetAllHardForksInOrder() {
		t.Run(name, func(t *testing.T) {
			storage, err := netrules.InitialStorage(opera.FakeNetRules(upgrades))
			require.NoError(t, err)
			require.Equal(t, common.BigToHash(big.NewInt(int64(want))), storage[netrules.SlotFor(netrules.FieldHardFork)])
		})
		want++
	}
}

func TestReadRules_ReturnsTheRulesWrittenThroughTheContract(t *testing.T) {
	rules := opera.FakeNetRules(opera.Upgrades{
		Sonic: true, Allegro: true, Brio: true, Canto: true,
		GasSubsidies: true, TransactionBundles: true, TransactionPriorities: true,
		SingleProposerBlockFormation: true, AccountFreeze: true,
	})
	sdb := newState(t)
	values, err := netrules.Encode(rules)
	require.NoError(t, err)
	_, err = call(t, sdb, "set", values)
	require.NoError(t, err)
	got, err := call(t, sdb, "get")
	require.NoError(t, err)
	require.Equal(t, []any{values}, got)

	// The base holds zero for every rule the contract covers, so the result only
	// equals rules if the contract covers all of them.
	base := opera.Rules{NetworkID: rules.NetworkID, Name: rules.Name}
	read, err := netrules.ReadRules(sdb, base)
	require.NoError(t, err)
	require.Equal(t, rules, read)
}

func TestReadRules_RejectsValuesNoRuleCanTake(t *testing.T) {
	tests := map[string]struct {
		index       uint64
		value       *big.Int
		unsupported bool
	}{
		"unknown hard fork":        {index: netrules.FieldHardFork, value: big.NewInt(int64(netrules.HardForkCanto) + 1), unsupported: true},
		"hard fork beyond 64 bits": {index: netrules.FieldHardFork, value: new(big.Int).Lsh(big.NewInt(1), 64), unsupported: true},
		"unknown feature":          {index: netrules.FieldFeatures, value: big.NewInt(1 << 5), unsupported: true},
		"feature beyond 64 bits":   {index: netrules.FieldFeatures, value: new(big.Int).Lsh(big.NewInt(1), 64), unsupported: true},
		"32-bit field overflow":    {index: netrules.FieldFeatures + 1 /* Dag.MaxParents */, value: big.NewInt(1 << 32), unsupported: false},
		"64-bit field overflow":    {index: netrules.FieldCount - 1 /* LongGasPower.MinStartupGas */, value: new(big.Int).Lsh(big.NewInt(1), 64), unsupported: false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			rules := opera.FakeNetRules(opera.GetCantoUpgrades())
			sdb := newState(t)
			storage, err := netrules.InitialStorage(rules)
			require.NoError(t, err)
			for slot, value := range storage {
				sdb.SetState(netrules.GetAddress(), slot, value)
			}
			_, err = netrules.ReadRules(sdb, rules)
			require.NoError(t, err)

			sdb.SetState(netrules.GetAddress(), netrules.SlotFor(test.index), common.BigToHash(test.value))
			_, err = netrules.ReadRules(sdb, rules)
			require.Error(t, err)
			require.Equal(t, test.unsupported, errors.Is(err, netrules.ErrUnsupported))
		})
	}
}

func TestReadRules_IgnoresFieldsBeyondFieldCount(t *testing.T) {
	rules := opera.FakeNetRules(opera.GetCantoUpgrades())
	sdb := newState(t)
	storage, err := netrules.InitialStorage(rules)
	require.NoError(t, err)
	for slot, value := range storage {
		sdb.SetState(netrules.GetAddress(), slot, value)
	}
	for i := netrules.FieldCount; i < netrules.FieldCount+4; i++ {
		sdb.SetState(netrules.GetAddress(), netrules.SlotFor(i), common.MaxHash)
	}
	read, err := netrules.ReadRules(sdb, rules)
	require.NoError(t, err)
	require.Equal(t, rules, read)
}

func TestNetworkRules_ContractRejectsLoweringTheHardFork(t *testing.T) {
	sdb := newState(t)
	var values [netrules.FieldCount]*big.Int
	for i := range values {
		values[i] = big.NewInt(int64(netrules.HardForkCanto))
	}
	_, err := call(t, sdb, "set", values)
	require.NoError(t, err)

	values[netrules.FieldHardFork] = big.NewInt(int64(netrules.HardForkBrio))
	_, err = call(t, sdb, "set", values)
	require.Error(t, err)
}

func TestNetworkRules_SetCostsLessThanTheGasBoundOfRuleChanges(t *testing.T) {
	// Writing every field from zero behind the proxy is the costliest set.
	sdb := newState(t)
	impl := netrules.GetImplementationAddress()
	sdb.SetCode(impl, netrules.GetCode(), tracing.CodeChangeGenesis)
	sdb.SetCode(netrules.GetAddress(), proxy.GetCode(), tracing.CodeChangeGenesis)
	sdb.SetState(netrules.GetAddress(), proxy.GetSlotForImplementation(), common.BytesToHash(impl[:]))
	var values [netrules.FieldCount]*big.Int
	for i := range values {
		values[i] = big.NewInt(1)
	}
	parsed, err := netrules.NetworkRulesMetaData.GetAbi()
	require.NoError(t, err)
	input, err := parsed.Pack("set", values)
	require.NoError(t, err)
	_, left, err := runtime.Call(netrules.GetAddress(), input, &runtime.Config{State: sdb})
	require.NoError(t, err)
	require.Equal(t, common.BigToHash(big.NewInt(1)), sdb.GetState(netrules.GetAddress(), netrules.SlotFor(netrules.FieldCount-1)))

	gas := math.MaxUint64 - left + params.TxGas + params.TxDataNonZeroGasEIP2028*uint64(len(input))
	require.Less(t, gas, opera.UpperBoundForRuleChangeGasCosts())
}
