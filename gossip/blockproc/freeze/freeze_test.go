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

// allFeatures enables every upgrade a system contract is deployed with.
var allFeatures = opera.Upgrades{Allegro: true, GasSubsidies: true, TransactionPriorities: true, AccountFreeze: true}

// newCheckers creates, for each Checker implementation, a function returning
// its checker for a block starting from db. The cached checker is one instance
// loaded again at every block start.
var newCheckers = map[string]func() func(opera.Upgrades, StateReader) Checker{
	"uncached": func() func(opera.Upgrades, StateReader) Checker {
		return func(upgrades opera.Upgrades, db StateReader) Checker { return NewUncachedRegistryChecker(upgrades, db) }
	},
	"cached": func() func(opera.Upgrades, StateReader) Checker {
		checker := &CachedRegistryChecker{}
		return func(upgrades opera.Upgrades, db StateReader) Checker {
			checker.Load(upgrades, db)
			return checker
		}
	},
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

func TestCachedRegistryChecker_Load_KeepsTheSetsWhileTheRevisionIsUnchanged(t *testing.T) {
	db, call := newRegistryBehindProxy(t)
	account := common.Address{0xa}
	call("setFrozen", account, true)
	db.Finalise(params.Rules{})
	checker := NewCachedRegistryChecker(opera.Upgrades{AccountFreeze: true}, db)

	// a write bypassing the contract changes the set but not the revision
	db.SetState(registry.GetAddress(), registry.GetFrozenListEntrySlot(0), common.Hash{31: 0xb})
	db.Finalise(params.Rules{})
	checker.Load(opera.Upgrades{AccountFreeze: true}, db)
	require.True(t, checker.IsFrozen(account))
}

func TestCheckers_DisabledReportsNothing(t *testing.T) {
	db, call := newRegistryBehindProxy(t)
	account := common.Address{0xa}
	call("setFrozen", account, true)
	call("setOptedOut", account, true)
	db.Finalise(params.Rules{})
	for name, newChecker := range newCheckers {
		t.Run(name, func(t *testing.T) {
			checkerForBlock := newChecker()
			for _, enabled := range []bool{false, true, false, true} {
				checker := checkerForBlock(opera.Upgrades{AccountFreeze: enabled}, db)
				require.Equal(t, enabled, checker.IsEnabled())
				require.Equal(t, enabled, checker.IsFrozen(account))
				require.Equal(t, enabled, checker.IsOptedOut(account))
			}
		})
	}
}

func TestCheckers_IsFrozen_ExemptsZeroAddressSystemAddressAndSystemContracts(t *testing.T) {
	db, call := newRegistryBehindProxy(t)
	exempt := []common.Address{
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
	}
	for _, addr := range exempt {
		call("setFrozen", addr, true)
	}
	db.Finalise(params.Rules{})
	for name, newChecker := range newCheckers {
		t.Run(name, func(t *testing.T) {
			checker := newChecker()(allFeatures, db)
			for _, addr := range exempt {
				require.False(t, checker.IsFrozen(addr))
			}
		})
	}
}

func TestCheckers_IsFrozen_FreezesSystemContractsWithoutTheirUpgrade(t *testing.T) {
	db, call := newRegistryBehindProxy(t)
	notDeployed := []common.Address{params.HistoryStorageAddress, subsidies.GetAddress(), priorities.GetAddress()}
	for _, addr := range notDeployed {
		call("setFrozen", addr, true)
	}
	db.Finalise(params.Rules{})
	for name, newChecker := range newCheckers {
		t.Run(name, func(t *testing.T) {
			checkerForBlock := newChecker()
			for _, deployed := range []bool{false, true, false} {
				upgrades := opera.Upgrades{AccountFreeze: true}
				if deployed {
					upgrades = allFeatures
				}
				checker := checkerForBlock(upgrades, db)
				for _, addr := range notDeployed {
					require.Equal(t, !deployed, checker.IsFrozen(addr))
				}
			}
		})
	}
}

func TestCheckers_IsFrozen_FreezesRegistryImplementations(t *testing.T) {
	db, call := newRegistryBehindProxy(t)
	implementations := []common.Address{subsidies.GetImplementationAddress(), priorities.GetImplementationAddress(), registry.GetImplementationAddress()}
	for _, addr := range implementations {
		call("setFrozen", addr, true)
	}
	db.Finalise(params.Rules{})
	for name, newChecker := range newCheckers {
		t.Run(name, func(t *testing.T) {
			checker := newChecker()(allFeatures, db)
			for _, addr := range implementations {
				require.True(t, checker.IsFrozen(addr))
			}
		})
	}
}

func TestCheckers_ReadOnlyCommittedState(t *testing.T) {
	for name, newChecker := range newCheckers {
		t.Run(name, func(t *testing.T) {
			db, call := newRegistryBehindProxy(t)
			account, token := common.Address{0xa}, common.Address{0x7}
			call("setFrozen", account, true)
			call("setOptedOut", token, true)
			checkerForBlock := newChecker()
			checker := checkerForBlock(allFeatures, db)
			require.False(t, checker.IsFrozen(account))
			require.False(t, checker.IsOptedOut(token))

			db.Finalise(params.Rules{})
			checker = checkerForBlock(allFeatures, db)
			require.True(t, checker.IsFrozen(account))
			require.True(t, checker.IsOptedOut(token))
		})
	}
}

func TestCheckers_ListAnAddressAddedTwiceOnlyOnce(t *testing.T) {
	db, call := newRegistryBehindProxy(t)
	addr := common.Address{0xa}
	call("setFrozen", addr, true)
	call("setFrozen", addr, true)
	call("setFrozen", addr, false)
	db.Finalise(params.Rules{})
	for name, newChecker := range newCheckers {
		t.Run(name, func(t *testing.T) {
			require.False(t, newChecker()(allFeatures, db).IsFrozen(addr))
		})
	}
}

func TestCheckers_AnswerAlikeForTheSameState(t *testing.T) {
	db, call := newRegistryBehindProxy(t)
	a, b, c, other := common.Address{0xa}, common.Address{0xb}, common.Address{0xc}, common.Address{0xd}
	for _, addr := range []common.Address{a, b, c, {}, params.SystemAddress, sfc.ContractAddress} {
		call("setFrozen", addr, true)
		call("setOptedOut", addr, true)
	}
	call("setFrozen", a, false) // moves the last member into a's position
	call("setOptedOut", b, false)
	db.Finalise(params.Rules{})

	for name, newChecker := range newCheckers {
		t.Run(name, func(t *testing.T) {
			checker := newChecker()(allFeatures, db)
			for addr, want := range map[common.Address]struct{ frozen, optedOut bool }{
				a:                    {frozen: false, optedOut: true},
				b:                    {frozen: true, optedOut: false},
				c:                    {frozen: true, optedOut: true},
				other:                {frozen: false, optedOut: false},
				{}:                   {frozen: false, optedOut: true},
				params.SystemAddress: {frozen: false, optedOut: true},
				sfc.ContractAddress:  {frozen: false, optedOut: true},
			} {
				require.Equal(t, want.frozen, checker.IsFrozen(addr))
				require.Equal(t, want.optedOut, checker.IsOptedOut(addr))
			}
		})
	}
}

func TestCheckers_AnswerLikeTheRegistryContractAfterEveryChange(t *testing.T) {
	a, b := common.Address{0xa}, common.Address{0xb}
	for name, newChecker := range newCheckers {
		t.Run(name, func(t *testing.T) {
			db, call := newRegistryBehindProxy(t)
			checkerForBlock := newChecker()
			for _, change := range []struct {
				method  string
				addr    common.Address
				value   bool
				enabled bool // in the block after the change
			}{
				{"setFrozen", a, true, true},
				{"setFrozen", a, false, true},
				{"setOptedOut", b, true, true},
				{"setOptedOut", b, false, true},
				{"setFrozen", b, true, false},
				{"setFrozen", b, true, true}, // a member added again leaves the registry unchanged
			} {
				call(change.method, change.addr, change.value)
				db.Finalise(params.Rules{})
				checker := checkerForBlock(opera.Upgrades{AccountFreeze: change.enabled}, db)
				for _, addr := range []common.Address{a, b} {
					require.Equal(t, change.enabled && call("isFrozen", addr)[0].(bool), checker.IsFrozen(addr))
					require.Equal(t, change.enabled && call("isOptedOut", addr)[0].(bool), checker.IsOptedOut(addr))
				}
			}
		})
	}
}

func TestCheckers_KeepTheBlockStartAnswersWhenTheRegistryChangesMidBlock(t *testing.T) {
	db, call := newRegistryBehindProxy(t)
	account, token := common.Address{0xa}, common.Address{0x7}
	call("setFrozen", account, true)
	db.Finalise(params.Rules{})

	checkers := map[string]Checker{
		"point queries": NewUncachedRegistryChecker(allFeatures, db.Copy()),
		"loaded sets":   NewCachedRegistryChecker(allFeatures, db),
	}
	// earlier transactions of the block change the registry
	call("setFrozen", account, false)
	call("setOptedOut", token, true)
	db.Finalise(params.Rules{})

	for name, checker := range checkers {
		t.Run(name, func(t *testing.T) {
			require.True(t, checker.IsFrozen(account))
			require.False(t, checker.IsOptedOut(token))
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
