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
	"fmt"
	"testing"

	"github.com/0xsoniclabs/sonic/gossip"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/Fantom-foundation/lachesis-base/kvdb/memorydb"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
)

// newReplayBackend executes a recorded chain and returns an RPC backend serving the
// result. rawBlocks are the blocks after the genesis block, in order. Every block
// has to use the recorded amount of gas and produce the recorded receipts.
//
// The blocks are run by Sonic's ledger and transaction processing, but in the
// environment recorded in their headers rather than in one derived from Sonic's
// rules; see recordedEVM. The ledger commits the world state, its archive, the
// transactions, the receipts and the log index to the evmstore.Store the live node
// uses, so that the RPC layer reads what Sonic wrote; see replayBackend. The block
// history consists of the recorded blocks.
//
// Block rewards, withdrawals and the system calls other than the one of EIP-2935
// are not applied, so the state may differ from the recorded chain's in their
// effects.
func newReplayBackend(t *testing.T, genesis *core.Genesis, rawBlocks []*types.Block) *replayBackend {
	evmStore := evmstore.NewStore(memorydb.New(), gossip.MemTestStoreConfig(t.TempDir()).EVM, nil)
	require.NoError(t, evmStore.Open())
	t.Cleanup(func() { require.NoError(t, evmStore.Close()) })

	db := newGenesisState(t, evmStore, genesis.Alloc)
	store := newRecordedChainStore(evmStore, genesis.ToBlock(), rawBlocks, db.GetStateHash())
	ledger := gossip.NewLedger(
		store,
		&recordedEVM{chainConfig: genesis.Config, blocks: store.recorded},
		nil,  // no block feed
		true, // index transactions
	)
	for _, block := range rawBlocks {
		require.NoError(t, replayBlock(ledger, genesis.Config, block), "failed to replay block %d", block.NumberU64())
	}
	return &replayBackend{
		store:       store,
		chainConfig: genesis.Config,
		upgrades:    upgradeHeights(genesis.Config, rawBlocks),
	}
}

// upgradeHeights returns the Sonic upgrades matching the forks of a recorded
// chain, in ascending order of their activation heights. The RPC layer derives
// the network rules of a block from them.
func upgradeHeights(config *params.ChainConfig, rawBlocks []*types.Block) []opera.UpgradeHeight {
	current := opera.Upgrades{
		Berlin: config.BerlinBlock != nil,
		London: config.LondonBlock != nil,
		Sonic:  config.CancunTime != nil,
	}
	heights := []opera.UpgradeHeight{opera.MakeUpgradeHeight(current, 0)}
	for _, block := range rawBlocks {
		next := current
		next.Allegro = config.IsPrague(block.Number(), block.Time())
		next.Brio = config.IsOsaka(block.Number(), block.Time())
		if next != current {
			heights = append(heights, opera.MakeUpgradeHeight(next, idx.Block(block.NumberU64())))
			current = next
		}
	}
	return heights
}

// replayBlock executes a recorded block on top of the ledger's head, checks the
// result against the recorded header, and commits it.
func replayBlock(
	ledger gossip.Ledger,
	chainConfig *params.ChainConfig,
	block *types.Block,
) error {
	head, err := ledger.Head()
	if err != nil {
		return err
	}
	if next := head.Block().Number + 1; next != block.NumberU64() {
		return fmt.Errorf("the next block of the ledger is %d", next)
	}

	// The epoch and the rules do not matter: recordedEVM ignores them.
	executing, err := head.BeginBlock(gossip.BlockParams{
		Time:                     inter.Timestamp(block.Time() * 1e9),
		PrevRandao:               block.MixDigest(),
		GasLimit:                 block.GasLimit(),
		UserTransactionsGasLimit: block.GasLimit(),
		Rules:                    opera.Rules{NetworkID: chainConfig.ChainID.Uint64()},
	}, nil)
	if err != nil {
		return fmt.Errorf("failed to begin: %w", err)
	}
	executing.Run(block.Transactions())
	finalized, err := executing.Finalize()
	if err != nil {
		return fmt.Errorf("failed to finalize: %w", err)
	}

	candidate := finalized.Candidate()
	if err := checkCandidate(candidate, chainConfig, block); err != nil {
		return err
	}

	// Sonic's header differs from the recorded one, and so does its hash.
	for _, receipt := range candidate.Receipts {
		for _, log := range receipt.Logs {
			log.BlockHash = block.Hash()
		}
	}
	finalized.Commit().Publish()
	return nil
}

// checkCandidate checks the gas and the receipts of an executed block against the
// recorded header.
func checkCandidate(
	candidate *gossip.BlockCandidate,
	chainConfig *params.ChainConfig,
	block *types.Block,
) error {
	if candidate.NumSkipped != 0 {
		return fmt.Errorf("%d of %d transactions were skipped", candidate.NumSkipped, len(block.Transactions()))
	}
	if got, want := candidate.Block.GasUsed, block.GasUsed(); got != want {
		return fmt.Errorf("used %d gas, but %d gas is recorded", got, want)
	}
	// Receipts of earlier blocks commit to the state root, which Sonic encodes
	// differently.
	if chainConfig.IsByzantium(block.Number()) {
		if got, want := candidate.Block.ReceiptsHashRoot, block.ReceiptHash(); got != want {
			return fmt.Errorf("receipts root is %v, but %v is recorded", got, want)
		}
	}
	return nil
}

// newGenesisState writes the genesis accounts to a store that holds no blocks yet, as
// block 0, and returns its writable state.
func newGenesisState(t *testing.T, store *evmstore.Store, accounts types.GenesisAlloc) state.StateDB {
	current, err := store.GetCurrentStateDb()
	require.NoError(t, err)
	root := current.GetStateHash()
	current.Release()
	db, err := store.GetLiveStateDb(hash.Hash(root))
	require.NoError(t, err)

	db.BeginBlock(0)
	db.SetTxContext(common.Hash{}, 0, 0)
	for addr, account := range accounts {
		if account.Balance != nil {
			db.AddBalance(addr, uint256.MustFromBig(account.Balance), tracing.BalanceIncreaseGenesisBalance)
		}
		if account.Nonce != 0 {
			db.SetNonce(addr, account.Nonce, tracing.NonceChangeGenesis)
		}
		if len(account.Code) > 0 {
			db.SetCode(addr, account.Code, tracing.CodeChangeGenesis)
		}
		for key, value := range account.Storage {
			db.SetState(addr, key, value)
		}
	}
	db.EndTransaction()
	require.NoError(t, evmstore.EndBlockAndCommit(db, 0))
	return db
}
