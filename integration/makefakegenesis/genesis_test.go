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

package makefakegenesis_test

import (
	"slices"
	"testing"

	"github.com/0xsoniclabs/sonic/gossip"
	freezeRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/netrules"
	priorityRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/priorities/registry"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/proxy"
	subsidiesRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/subsidies/registry"
	"github.com/0xsoniclabs/sonic/integration/makefakegenesis"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/contracts/driver"
	"github.com/0xsoniclabs/sonic/opera/contracts/driverauth"
	"github.com/0xsoniclabs/sonic/opera/contracts/evmwriter"
	"github.com/0xsoniclabs/sonic/opera/contracts/netinit"
	"github.com/0xsoniclabs/sonic/opera/contracts/sfc"
	"github.com/0xsoniclabs/sonic/opera/genesisstore"
	"github.com/0xsoniclabs/sonic/utils"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/params"
	"github.com/stretchr/testify/require"
)

type systemContract struct {
	name    string // name in JSON genesis files
	address common.Address
	code    []byte
	storage map[common.Hash]common.Hash
}

func TestFakeGenesis_DeploysSystemContracts(t *testing.T) {
	base := []systemContract{
		{name: "NetworkInitializer", address: netinit.ContractAddress, code: netinit.GetContractBin()},
		{name: "NodeDriver", address: driver.ContractAddress, code: driver.GetContractBin()},
		{name: "NodeDriverAuth", address: driverauth.ContractAddress, code: driverauth.GetContractBin()},
		{name: "SFC", address: sfc.ContractAddress, code: sfc.GetContractBin()},
		{name: "EvmWriter", address: evmwriter.ContractAddress, code: []byte{0}},
	}
	history := systemContract{name: "HistoryStorage", address: params.HistoryStorageAddress, code: params.HistoryStorageCode}
	pointingAt := func(implementation common.Address) map[common.Hash]common.Hash {
		return map[common.Hash]common.Hash{proxy.GetSlotForImplementation(): common.BytesToHash(implementation[:])}
	}
	registries := []systemContract{
		{name: "GasSubsidiesRegistryProxy", address: subsidiesRegistry.GetAddress(), code: proxy.GetCode(), storage: pointingAt(subsidiesRegistry.GetImplementationAddress())},
		{name: "GasSubsidiesRegistryImplementation", address: subsidiesRegistry.GetImplementationAddress(), code: subsidiesRegistry.GetCode()},
		{name: "PriorityRegistryProxy", address: priorityRegistry.GetAddress(), code: proxy.GetCode(), storage: pointingAt(priorityRegistry.GetImplementationAddress())},
		{name: "PriorityRegistryImplementation", address: priorityRegistry.GetImplementationAddress(), code: priorityRegistry.GetCode()},
		{name: "FreezeRegistryProxy", address: freezeRegistry.GetAddress(), code: proxy.GetCode(), storage: pointingAt(freezeRegistry.GetImplementationAddress())},
		{name: "FreezeRegistryImplementation", address: freezeRegistry.GetImplementationAddress(), code: freezeRegistry.GetCode()},
	}
	every := opera.GetAllegroUpgrades()
	every.GasSubsidies, every.TransactionPriorities, every.AccountFreeze = true, true, true
	canto := opera.GetCantoUpgrades()
	netRules := []systemContract{
		{name: "NetworkRulesProxy", address: netrules.GetAddress(), code: proxy.GetCode(), storage: pointingAt(netrules.GetImplementationAddress())},
		{name: "NetworkRulesImplementation", address: netrules.GetImplementationAddress(), code: netrules.GetCode()},
	}

	tests := map[string]struct {
		json     bool
		upgrades opera.Upgrades
		want     []systemContract
	}{
		"store/Sonic":         {json: false, upgrades: opera.GetSonicUpgrades(), want: base},
		"store/every feature": {json: false, upgrades: every, want: slices.Concat(base, []systemContract{history}, registries)},
		"store/Canto":         {json: false, upgrades: canto, want: slices.Concat(base, []systemContract{history}, netRules)},
		"JSON/Sonic":          {json: true, upgrades: opera.GetSonicUpgrades(), want: base},
		"JSON/every feature":  {json: true, upgrades: every, want: slices.Concat(base, []systemContract{history}, registries)},
		"JSON/Canto":          {json: true, upgrades: canto, want: slices.Concat(base, []systemContract{history}, netRules)},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var genStore *genesisstore.Store
			var err error
			if test.json {
				genesis := makefakegenesis.GenerateFakeJsonGenesis(test.upgrades, makefakegenesis.CreateEqualValidatorStake(1))
				var withCode []systemContract
				for _, acc := range genesis.Accounts {
					if len(acc.Code) > 0 {
						withCode = append(withCode, systemContract{name: acc.Name, address: acc.Address, code: acc.Code, storage: acc.Storage})
					}
				}
				require.Equal(t, test.want, withCode)
				genStore, err = makefakegenesis.ApplyGenesisJson(genesis, t.TempDir())
			} else {
				genStore, err = makefakegenesis.FakeGenesisStore(1, utils.ToFtmU256(1e18), utils.ToFtmU256(8e6), test.upgrades, t.TempDir())
			}
			require.NoError(t, err)
			store, err := gossip.NewMemStore(t)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			require.NoError(t, store.ApplyGenesis(genStore.Genesis()))
			db, err := store.EvmStore().GetCurrentStateDb()
			require.NoError(t, err)
			defer db.Release()

			for _, c := range slices.Concat(base, []systemContract{history}, registries, netRules) {
				if !slices.ContainsFunc(test.want, func(w systemContract) bool { return w.address == c.address }) {
					require.Empty(t, db.GetCode(c.address))
					continue
				}
				require.Equal(t, c.code, db.GetCode(c.address))
				require.NotZero(t, db.GetNonce(c.address))
				for key, val := range c.storage {
					require.Equal(t, val, db.GetState(c.address, key))
				}
			}
			if test.upgrades.Canto {
				storage, err := netrules.InitialStorage(opera.FakeNetRules(canto))
				require.NoError(t, err)
				for key, val := range storage {
					require.Equal(t, val, db.GetState(netrules.GetAddress(), key))
				}
			}
		})
	}
}

func TestJsonGenesis_BeforeCanto_LeavesTheStorageAtTheNetworkRulesAddressUnset(t *testing.T) {
	genesis := makefakegenesis.GenerateFakeJsonGenesis(opera.GetBrioUpgrades(), makefakegenesis.CreateEqualValidatorStake(1))
	genesis.Accounts = append(genesis.Accounts, makefakegenesis.Account{Address: netrules.GetAddress(), Code: []byte{1}})
	genStore, err := makefakegenesis.ApplyGenesisJson(genesis, t.TempDir())
	require.NoError(t, err)
	store, err := gossip.NewMemStore(t)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.ApplyGenesis(genStore.Genesis()))
	db, err := store.EvmStore().GetCurrentStateDb()
	require.NoError(t, err)
	defer db.Release()

	require.Zero(t, db.GetState(netrules.GetAddress(), netrules.SlotFor(netrules.FieldFeatures+1)))
}
