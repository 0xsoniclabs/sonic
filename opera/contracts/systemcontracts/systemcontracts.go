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

// Package systemcontracts lists the system contracts, with the code and storage
// fake genesis deploys them with. The fake genesis builders, eth_config and the
// account freeze exemption all read it.
package systemcontracts

import (
	"bytes"
	"maps"
	"slices"

	freezeRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/netrules"
	priorityRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/priorities/registry"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/proxy"
	subsidiesRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/subsidies/registry"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/contracts/driver"
	"github.com/0xsoniclabs/sonic/opera/contracts/driverauth"
	"github.com/0xsoniclabs/sonic/opera/contracts/evmwriter"
	"github.com/0xsoniclabs/sonic/opera/contracts/netinit"
	"github.com/0xsoniclabs/sonic/opera/contracts/sfc"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/params"
)

// Contract is a system contract, deployed by fake genesis.
type Contract struct {
	Name      string         // name in JSON genesis files
	ConfigKey string         // name reported by eth_config; empty if not reported
	Address   common.Address // address the contract is deployed at
	Code      []byte
	Storage   map[common.Hash]common.Hash
	enabled   func(opera.Upgrades) bool // nil if deployed with every upgrade
	// fakeNetOnly marks an address used only by fake genesis; real networks
	// deploy this contract elsewhere.
	fakeNetOnly bool
}

// all returns every system contract.
func all() []Contract {
	return slices.Concat(
		[]Contract{
			{Name: "NetworkInitializer", Address: netinit.ContractAddress, Code: netinit.GetContractBin()},
			{Name: "NodeDriver", Address: driver.ContractAddress, Code: driver.GetContractBin()},
			{Name: "NodeDriverAuth", Address: driverauth.ContractAddress, Code: driverauth.GetContractBin()},
			{Name: "SFC", Address: sfc.ContractAddress, Code: sfc.GetContractBin()},
			{Name: "EvmWriter", Address: evmwriter.ContractAddress, Code: []byte{0}}, // non-zero code for a pre-compiled contract
			{
				Name:      "HistoryStorage",
				ConfigKey: "HISTORY_STORAGE_ADDRESS",
				Address:   params.HistoryStorageAddress,
				Code:      params.HistoryStorageCode,
				enabled:   func(u opera.Upgrades) bool { return u.Allegro },
			},
		},
		proxied(
			"GasSubsidiesRegistry",
			"GAS_SUBSIDY_REGISTRY_ADDRESS",
			subsidiesRegistry.GetAddress(),
			subsidiesRegistry.GetImplementationAddress(),
			subsidiesRegistry.GetCode(),
			func(u opera.Upgrades) bool { return u.GasSubsidies },
		),
		proxied(
			"PriorityRegistry",
			"TRANSACTION_PRIORITY_REGISTRY_ADDRESS",
			priorityRegistry.GetAddress(),
			priorityRegistry.GetImplementationAddress(),
			priorityRegistry.GetCode(),
			func(u opera.Upgrades) bool { return u.TransactionPriorities },
		),
		proxied(
			"FreezeRegistry",
			"ACCOUNT_FREEZE_REGISTRY_ADDRESS",
			freezeRegistry.GetAddress(),
			freezeRegistry.GetImplementationAddress(),
			freezeRegistry.GetCode(),
			func(u opera.Upgrades) bool { return u.AccountFreeze },
		),
		proxied(
			"NetworkRules",
			"NETWORK_RULES_ADDRESS",
			netrules.GetAddress(),
			netrules.GetImplementationAddress(),
			netrules.GetCode(),
			func(u opera.Upgrades) bool { return u.Canto },
		),
	)
}

var byAddress = func() map[common.Address]Contract {
	contracts := all()
	res := make(map[common.Address]Contract, len(contracts))
	for _, c := range contracts {
		if !c.fakeNetOnly {
			res[c.Address] = c
		}
	}
	return res
}()

// Active returns copies of the contracts enabled by the given upgrades.
func Active(upgrades opera.Upgrades) []Contract {
	var res []Contract
	for _, c := range all() {
		if c.enabled == nil || c.enabled(upgrades) {
			c.Code = bytes.Clone(c.Code)
			c.Storage = maps.Clone(c.Storage)
			res = append(res, c)
		}
	}
	return res
}

// IsSystemContract reports whether addr is the address of a system contract
// enabled by the given upgrades. Addresses marked fakeNetOnly are not.
func IsSystemContract(addr common.Address, upgrades opera.Upgrades) bool {
	c, found := byAddress[addr]
	return found && (c.enabled == nil || c.enabled(upgrades))
}

// proxied returns a proxy at address pointing at an implementation holding code.
func proxied(name, configKey string, address, implementation common.Address, code []byte, enabled func(opera.Upgrades) bool) []Contract {
	return []Contract{
		{
			Name:      name + "Proxy",
			ConfigKey: configKey,
			Address:   address,
			Code:      proxy.GetCode(),
			Storage:   map[common.Hash]common.Hash{proxy.GetSlotForImplementation(): common.BytesToHash(implementation[:])},
			enabled:   enabled,
		},
		{Name: name + "Implementation", Address: implementation, Code: code, enabled: enabled, fakeNetOnly: true},
	}
}
