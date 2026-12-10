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

package ethapi

import (
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"maps"
	"math"

	freezeRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	priorityRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/priorities/registry"
	subsidiesRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/subsidies/registry"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/ethereum/go-ethereum/rpc"
)

// makeConfigFromUpgrade constructs the config that was active for the
// given block number based on the upgrade heights.
func makeConfigFromUpgrade(
	ctx context.Context,
	b Backend,
	upgradeHeight opera.UpgradeHeight,
) (*config, error) {

	chainID := b.ChainID()
	chainCfg := b.ChainConfig(upgradeHeight.Height)

	forkId, err := MakeForkId(upgradeHeight, b.GetGenesisID())
	if err != nil {
		// this can only fail if RLP encoding fails, which is unexpected
		return nil, fmt.Errorf("could not make fork id, %v", err)
	}

	// rpc.BlockNumber is a signed integer whose negative values name the block
	// tags, so a height that does not fit would not fail but silently resolve to
	// "latest" or "pending".
	if upgradeHeight.Height > math.MaxInt64 {
		return nil, fmt.Errorf("upgrade height %d exceeds the largest addressable block number", upgradeHeight.Height)
	}

	block, err := b.BlockByNumber(ctx, rpc.BlockNumber(int64(upgradeHeight.Height)))
	if err != nil {
		return nil, fmt.Errorf("could not get block %d to determine activation time, %v", upgradeHeight.Height, err)
	}

	if block == nil {
		return nil, fmt.Errorf("block %d not found to determine activation time", upgradeHeight.Height)
	}

	if block.Number == nil {
		return nil, fmt.Errorf("block %d carries no number", upgradeHeight.Height)
	}

	activationTime := uint64(block.Time.Unix())

	// The chain config resolves the upgrades active at a block from its height and its timestamp
	precompiled := make(contractRegistry)
	chainCfgRules := chainCfg.Rules(block.Number, true, activationTime)
	precompiles := vm.ActivePrecompiledContracts(chainCfgRules)
	maps.Copy(precompiles, opera.GetPrecompiles(upgradeHeight.Upgrades))
	for addr, c := range precompiles {
		precompiled[c.Name()] = addr
	}

	return &config{
		ActivationTime:  activationTime,
		BlockHeight:     (*hexutil.Big)(block.Number),
		ChainId:         (*hexutil.Big)(chainID),
		ForkId:          forkId[:],
		Precompiles:     precompiled,
		SystemContracts: activeSystemContracts(upgradeHeight.Upgrades),
	}, nil
}

// activeSystemContracts returns a map of system contract names to their addresses
// based on the active upgrade.
func activeSystemContracts(upgrade opera.Upgrades) contractRegistry {
	sysContracts := make(contractRegistry)
	if upgrade.Allegro {
		sysContracts["HISTORY_STORAGE_ADDRESS"] = params.HistoryStorageAddress
	}
	if upgrade.GasSubsidies {
		sysContracts["GAS_SUBSIDY_REGISTRY_ADDRESS"] = subsidiesRegistry.GetAddress()
	}
	if upgrade.TransactionPriorities {
		sysContracts["TRANSACTION_PRIORITY_REGISTRY_ADDRESS"] = priorityRegistry.GetAddress()
	}
	if upgrade.AccountFreeze {
		sysContracts["ACCOUNT_FREEZE_REGISTRY_ADDRESS"] = freezeRegistry.GetAddress()
	}
	return sysContracts
}

type forkId [4]byte

// MakeForkId creates a fork ID from the given upgrade.
// The Fork ID is calculated as the CRC32 checksum of the RLP encoding of the upgrade,
// the block number, and the genesis ID.
//
// CRC32(genesisId || bigEndian(upgrade.Height) || Rlp(upgrade))
func MakeForkId(upgrade opera.UpgradeHeight, genesisId common.Hash) (forkId, error) {
	upgradeRlp, err := rlp.EncodeToBytes(upgrade.Upgrades)
	if err != nil {
		return forkId{}, fmt.Errorf("could not encode upgrade to RLP, %v", err)
	}

	forkId := crc32.ChecksumIEEE(genesisId.Bytes())
	blockNumberBytes := binary.BigEndian.AppendUint64(nil, uint64(upgrade.Height))
	forkId = crc32.Update(forkId, crc32.IEEETable, blockNumberBytes)
	forkId = crc32.Update(forkId, crc32.IEEETable, upgradeRlp)

	return [4]byte(binary.BigEndian.AppendUint32(nil, forkId)), nil
}
