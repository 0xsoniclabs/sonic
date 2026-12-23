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

package systemcontracts

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

func TestActive_ReturnsGatedContractsOnlyWithTheirUpgrade(t *testing.T) {
	always := []Contract{
		{Name: "NetworkInitializer", Address: common.HexToAddress("0xd1005eed00000000000000000000000000000000")},
		{Name: "NodeDriver", Address: common.HexToAddress("0xd100a01e00000000000000000000000000000000")},
		{Name: "NodeDriverAuth", Address: common.HexToAddress("0xd100ae0000000000000000000000000000000000")},
		{Name: "SFC", Address: common.HexToAddress("0xfc00face00000000000000000000000000000000")},
		{Name: "EvmWriter", Address: common.HexToAddress("0xd100ec0000000000000000000000000000000000")},
	}
	tests := map[string]struct {
		upgrades opera.Upgrades
		gated    []Contract
	}{
		"none": {},
		"Allegro": {
			upgrades: opera.Upgrades{Allegro: true},
			gated: []Contract{
				{Name: "HistoryStorage", ConfigKey: "HISTORY_STORAGE_ADDRESS", Address: common.HexToAddress("0x0000F90827F1C53a10cb7A02335B175320002935")},
			},
		},
		"GasSubsidies": {
			upgrades: opera.Upgrades{GasSubsidies: true},
			gated: []Contract{
				{Name: "GasSubsidiesRegistryProxy", ConfigKey: "GAS_SUBSIDY_REGISTRY_ADDRESS", Address: common.HexToAddress("0x7d0E23398b6CA0eC7Cdb5b5Aad7F1b11215012d2")},
				{Name: "GasSubsidiesRegistryImplementation", Address: common.Address{1, 2, 3, 4, 5, 6, 7}},
			},
		},
		"TransactionPriorities": {
			upgrades: opera.Upgrades{TransactionPriorities: true},
			gated: []Contract{
				{Name: "PriorityRegistryProxy", ConfigKey: "TRANSACTION_PRIORITY_REGISTRY_ADDRESS", Address: common.HexToAddress("0x7072696f72697479000000000000000000000000")},
				{Name: "PriorityRegistryImplementation", Address: common.Address{1, 2, 3, 4, 5, 6, 8}},
			},
		},
		"AccountFreeze": {
			upgrades: opera.Upgrades{AccountFreeze: true},
			gated: []Contract{
				{Name: "FreezeRegistryProxy", ConfigKey: "ACCOUNT_FREEZE_REGISTRY_ADDRESS", Address: common.HexToAddress("0x667265657a650000000000000000000000000000")},
				{Name: "FreezeRegistryImplementation", Address: common.Address{1, 2, 3, 4, 5, 6, 9}},
			},
		},
		"Canto": {
			upgrades: opera.Upgrades{Canto: true},
			gated: []Contract{
				{Name: "NetworkRulesProxy", ConfigKey: "NETWORK_RULES_ADDRESS", Address: common.HexToAddress("0xd100c0f100000000000000000000000000000000")},
				{Name: "NetworkRulesImplementation", Address: common.Address{1, 2, 3, 4, 5, 6, 10}},
			},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var got []Contract
			for _, c := range Active(test.upgrades) {
				got = append(got, Contract{Name: c.Name, ConfigKey: c.ConfigKey, Address: c.Address})
			}
			require.Equal(t, append(always, test.gated...), got)
		})
	}
}

func TestActive_ReturnsCopies(t *testing.T) {
	var codes [][]byte
	var storages []map[common.Hash]common.Hash
	for _, c := range all() {
		codes = append(codes, bytes.Clone(c.Code))
		storages = append(storages, maps.Clone(c.Storage))
	}
	for _, c := range Active(opera.Upgrades{Allegro: true, GasSubsidies: true, TransactionPriorities: true, AccountFreeze: true, Canto: true}) {
		c.Code[0]++
		for key := range c.Storage {
			c.Storage[key] = common.Hash{}
		}
	}
	for i, c := range all() {
		require.Equal(t, codes[i], c.Code)
		require.Equal(t, storages[i], c.Storage)
	}
}

func TestIsSystemContract_ReportsActiveContractsExceptImplementations(t *testing.T) {
	for _, upgrades := range []opera.Upgrades{{}, {Allegro: true}, {GasSubsidies: true}, {TransactionPriorities: true}, {AccountFreeze: true}, {Canto: true}} {
		active := Active(upgrades)
		for _, c := range all() {
			isActive := slices.ContainsFunc(active, func(a Contract) bool { return a.Address == c.Address })
			require.Equal(t, isActive && !strings.HasSuffix(c.Name, "Implementation"), IsSystemContract(c.Address, upgrades))
		}
		require.False(t, IsSystemContract(common.Address{0x42}, upgrades))
	}
}
