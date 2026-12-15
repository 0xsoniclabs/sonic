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

package freeze

import (
	"math/big"
	"testing"

	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	priorities "github.com/0xsoniclabs/sonic/gossip/blockproc/priorities/registry"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/proxy"
	subsidies "github.com/0xsoniclabs/sonic/gossip/blockproc/subsidies/registry"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/contracts/driver"
	"github.com/0xsoniclabs/sonic/opera/contracts/driverauth"
	"github.com/0xsoniclabs/sonic/opera/contracts/evmwriter"
	"github.com/0xsoniclabs/sonic/opera/contracts/netinit"
	"github.com/0xsoniclabs/sonic/opera/contracts/sfc"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
)

// registryState is a StateReader holding only the registry's storage.
type registryState map[common.Hash]common.Hash

func (s registryState) GetStateAndCommittedState(addr common.Address, key common.Hash) (common.Hash, common.Hash) {
	if addr != registry.GetAddress() {
		return common.Hash{}, common.Hash{}
	}
	return s[key], s[key]
}

// allFeatures enables every upgrade a system contract is deployed with.
var allFeatures = opera.Upgrades{Allegro: true, GasSubsidies: true, TransactionPriorities: true, AccountFreeze: true}

func TestUncachedRegistryChecker_DisabledReportsNothing(t *testing.T) {
	account := common.Address{0xf}
	db := registryState{registry.GetFrozenPositionSlot(account): {31: 1}, registry.GetOptedOutPositionSlot(account): {31: 1}}
	tests := map[string]struct {
		enabled bool
	}{
		"enabled":  {enabled: true},
		"disabled": {enabled: false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			checker := NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: test.enabled}, db)
			require.Equal(t, test.enabled, checker.IsEnabled())
			require.Equal(t, test.enabled, checker.IsFrozen(account))
			require.Equal(t, test.enabled, checker.IsOptedOut(account))
		})
	}
}

func TestUncachedRegistryChecker_IsFrozen_ReadsRegistry(t *testing.T) {
	frozen, other := common.Address{0xf}, common.Address{0xa}
	db := registryState{registry.GetFrozenPositionSlot(frozen): {31: 1}}
	require.True(t, NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: true}, db).IsFrozen(frozen))
	require.False(t, NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: true}, db).IsFrozen(other))
}

func TestUncachedRegistryChecker_IsFrozen_ExemptsZeroAddressSystemAddressAndSystemContracts(t *testing.T) {
	for _, addr := range []common.Address{
		{},
		params.SystemAddress,
		registry.GetAddress(),
		sfc.ContractAddress,
		driver.ContractAddress,
		driverauth.ContractAddress,
		evmwriter.ContractAddress,
		subsidies.GetAddress(),
		priorities.GetAddress(),
		netinit.ContractAddress,
		params.HistoryStorageAddress,
	} {
		db := registryState{registry.GetFrozenPositionSlot(addr): common.Hash{31: 1}}
		require.False(t, NewUncachedRegistryChecker(allFeatures, db).IsFrozen(addr), "%v", addr)
	}
}

func TestUncachedRegistryChecker_IsFrozen_FreezesSystemContractsWithoutTheirUpgrade(t *testing.T) {
	for _, addr := range []common.Address{
		params.HistoryStorageAddress,
		subsidies.GetAddress(),
		priorities.GetAddress(),
	} {
		db := registryState{registry.GetFrozenPositionSlot(addr): common.Hash{31: 1}}
		require.True(t, NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: true}, db).IsFrozen(addr))
	}
}

func TestUncachedRegistryChecker_IsFrozen_FreezesRegistryImplementations(t *testing.T) {
	for _, addr := range []common.Address{
		subsidies.GetImplementationAddress(),
		priorities.GetImplementationAddress(),
		registry.GetImplementationAddress(),
	} {
		db := registryState{registry.GetFrozenPositionSlot(addr): common.Hash{31: 1}}
		require.True(t, NewUncachedRegistryChecker(allFeatures, db).IsFrozen(addr))
	}
}

func TestUncachedRegistryChecker_IsOptedOut_ReadsRegistry(t *testing.T) {
	token, other := common.Address{0x71}, common.Address{0x70}
	db := registryState{registry.GetOptedOutPositionSlot(token): {31: 1}}
	require.True(t, NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: true}, db).IsOptedOut(token))
	require.False(t, NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: true}, db).IsOptedOut(other))
}

func TestUncachedRegistryChecker_ReadsWhatTheRegistryContractCommitted(t *testing.T) {
	db, call := newRegistryBehindProxy(t)

	account, token := common.Address{0xa}, common.Address{0x7}
	checker := NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: true}, db)
	call("setFrozen", account, true)
	call("setOptedOut", token, true)
	require.False(t, checker.IsFrozen(account))
	require.False(t, checker.IsOptedOut(token))

	db.Finalise(params.Rules{})
	require.True(t, checker.IsFrozen(account))
	require.True(t, checker.IsOptedOut(token))
	require.False(t, checker.IsFrozen(token))
	require.False(t, checker.IsOptedOut(account))

	call("setFrozen", account, false)
	call("setOptedOut", token, false)
	require.True(t, checker.IsFrozen(account))
	require.True(t, checker.IsOptedOut(token))

	db.Finalise(params.Rules{})
	require.False(t, checker.IsFrozen(account))
	require.False(t, checker.IsOptedOut(token))
}

func TestUncachedRegistryChecker_ReadsSlotValuesLikeTheRegistryContract(t *testing.T) {
	account := common.Address{0xa}
	tests := map[string]common.Hash{
		"empty":              {},
		"one":                {31: 1},
		"other lowest byte":  {31: 2},
		"second-lowest byte": {30: 1},
		"highest byte":       {0: 1},
	}
	for name, value := range tests {
		t.Run(name, func(t *testing.T) {
			db, call := newRegistryBehindProxy(t)
			db.SetState(registry.GetAddress(), registry.GetFrozenPositionSlot(account), value)
			db.SetState(registry.GetAddress(), registry.GetOptedOutPositionSlot(account), value)
			db.Finalise(params.Rules{})

			checker := NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: true}, db)
			require.Equal(t, call("isFrozen", account)[0], checker.IsFrozen(account))
			require.Equal(t, call("isOptedOut", account)[0], checker.IsOptedOut(account))
		})
	}
}

// newRegistryBehindProxy returns a state holding the registry behind its proxy
// and a function calling a method of the registry, returning its outputs.
func newRegistryBehindProxy(t *testing.T) (*state.StateDB, func(method string, args ...any) []any) {
	t.Helper()
	db, err := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	require.NoError(t, err)
	implementation := registry.GetImplementationAddress()
	db.SetCode(registry.GetAddress(), proxy.GetCode(), tracing.CodeChangeUnspecified)
	db.SetState(registry.GetAddress(), proxy.GetSlotForImplementation(), common.BytesToHash(implementation.Bytes()))
	db.SetCode(implementation, registry.GetCode(), tracing.CodeChangeUnspecified)

	evm := vm.NewEVM(vm.BlockContext{
		CanTransfer: func(vm.StateDB, common.Address, *uint256.Int) bool { return true },
		Transfer:    func(vm.StateDB, common.Address, common.Address, *uint256.Int, *params.Rules) {},
		BlockNumber: big.NewInt(1),
		Time:        1,
		Random:      &common.Hash{},
	}, db, params.MergedTestChainConfig, vm.Config{})
	abi, err := registry.RegistryMetaData.GetAbi()
	require.NoError(t, err)
	return db, func(method string, args ...any) []any {
		t.Helper()
		input, err := abi.Pack(method, args...)
		require.NoError(t, err)
		output, _, err := evm.Call(common.Address{}, registry.GetAddress(), input, vm.NewGasBudget(1_000_000, 0), new(uint256.Int))
		require.NoError(t, err)
		outputs, err := abi.Unpack(method, output)
		require.NoError(t, err)
		return outputs
	}
}
