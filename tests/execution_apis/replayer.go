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
	"math/big"
	"testing"

	"github.com/0xsoniclabs/sonic/api/ethapi"
	"github.com/0xsoniclabs/sonic/api/rpctest"
	"github.com/0xsoniclabs/sonic/gossip"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/kvdb/memorydb"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

// BuildBackendFromReplay executes a recorded chain and returns an RPC backend
// serving the result.
//
// The blocks are run by Sonic's ledger and transaction processing, but in the
// environment recorded in their headers rather than in one derived from Sonic's
// rules; see recordedEVM. The ledger commits the world state, its archive, the
// receipts and the log index to the evmstore.Store the live node uses, so that
// the RPC layer reads what Sonic wrote.
//
// The block history the backend serves consists of the recorded headers.
//
// Along with the backend, the EVM store is returned: the log-filter API is served
// from its indexes rather than from the block history.
//
// rawBlocks are the blocks after the genesis block, in order. The store is closed
// when the test ends.
func BuildBackendFromReplay(
	t *testing.T,
	genesis *core.Genesis,
	rawBlocks []*types.Block,
) (ethapi.Backend, *evmstore.Store, error) {

	chainConfig := genesis.Config
	if chainConfig == nil || chainConfig.ChainID == nil {
		return nil, nil, fmt.Errorf("genesis is missing a chain config with a chain ID")
	}
	chainID := chainConfig.ChainID.Uint64()

	// The Sonic rules do not express the replayed chain's fork schedule (the chain
	// config does), but the RPC layer still consults them, so they have to follow
	// the chain's upgrade history.
	upgrades, err := rpctest.UpgradesFromChainConfigAndHistory(chainConfig, rawBlocks)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to derive network rules from chain config: %w", err)
	}
	replay, err := replayChain(t, genesis, rawBlocks)
	if err != nil {
		return nil, nil, err
	}
	evmStore := replay.evmStore

	// Historic-state requests are served from the archive the replay committed,
	// so that a query for an old block reports the state as of that block rather
	// than the state at the head of the chain.
	stateAt := func(number uint64) (state.StateDB, error) {
		root, found := replay.stateRoots[number]
		if !found {
			return nil, fmt.Errorf("no state root recorded for block %d", number)
		}
		return evmStore.GetBlockStateDb(new(big.Int).SetUint64(number), root)
	}

	builder := rpctest.NewBackendBuilder(t).
		WithChainID(chainID).
		WithEvmChainConfig(chainConfig).
		WithStateDB(replay.headState).
		WithStateProvider(stateAt).
		// The RPC paths that re-execute a message must use the same VM semantics
		// the blocks were replayed under. Sonic's excess-gas charge is what
		// separates the two: it burns 10% of the gas a message leaves unused, so a
		// traced or estimated call would report more gas than the recorded
		// receipts do.
		WithEthereumVmSemantics().
		WithBlockHistory(replay.blocks)
	for height, effective := range upgrades {
		builder = builder.WithUpgrade(height, effective)
	}
	return builder.Build(), evmStore, nil
}

// replayResult is what a replay leaves behind for an RPC backend to serve.
type replayResult struct {
	// blocks is the recorded block history, in order, starting at the genesis block.
	blocks []rpctest.Block
	// headState is the world state produced by the last replayed block.
	headState state.StateDB
	// evmStore holds the receipts, the transaction positions, the log index and
	// the archive the replay committed.
	evmStore *evmstore.Store
	// stateRoots maps a block number to the Sonic world-state root the replay
	// produced for it, which is the root the archive state of that block is
	// verified against. The recorded chain's own roots cannot be used: they are
	// Ethereum roots over a different state encoding.
	stateRoots map[uint64]common.Hash
}

// replayChain executes the recorded blocks on top of the genesis allocation and
// returns the resulting block history, states and EVM store. Every block has to
// use the recorded amount of gas and produce the recorded receipts.
//
// Block rewards, withdrawals and the system calls other than the one of EIP-2935
// are not applied, so the state may differ from the recorded chain's in their
// effects.
func replayChain(
	t *testing.T,
	genesis *core.Genesis,
	rawBlocks []*types.Block,
) (*replayResult, error) {
	store := evmstore.NewStore(memorydb.New(), gossip.MemTestStoreConfig(t.TempDir()).EVM, nil)
	if err := store.Open(); err != nil {
		return nil, fmt.Errorf("failed to open EVM store: %w", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("failed to close EVM store: %v", err)
		}
	})

	db, err := openLiveState(store)
	if err != nil {
		return nil, err
	}
	if err := applyGenesisAlloc(db, genesis.Alloc); err != nil {
		return nil, err
	}

	result, err := replayOnLedger(store, genesis, rawBlocks, db.GetStateHash())
	if err != nil {
		return nil, err
	}
	headRoot := result.stateRoots[uint64(len(rawBlocks))]
	if result.headState, err = store.GetLiveStateDb(hash.Hash(headRoot)); err != nil {
		return nil, fmt.Errorf("failed to open the head state: %w", err)
	}
	return result, nil
}

// replayOnLedger executes the recorded blocks on a ledger over the given store,
// whose state holds the genesis allocation and has the given root. The head state
// of the result is not set.
func replayOnLedger(
	store *evmstore.Store,
	genesis *core.Genesis,
	rawBlocks []*types.Block,
	genesisRoot common.Hash,
) (*replayResult, error) {
	genesisBlock := genesis.ToBlock()
	ledger := gossip.NewLedger(
		newRecordedChainStore(store, genesisBlock, rawBlocks, genesisRoot),
		newRecordedEVM(genesis.Config, rawBlocks),
		nil,  // no block feed
		true, // index transactions
	)

	result := &replayResult{
		blocks:     []rpctest.Block{rpctest.ConvertBlock(genesisBlock, nil)},
		evmStore:   store,
		stateRoots: map[uint64]common.Hash{0: genesisRoot},
	}
	for _, block := range rawBlocks {
		candidate, err := replayBlock(ledger, genesis.Config, block)
		if err != nil {
			return nil, fmt.Errorf("failed to replay block %d: %w", block.NumberU64(), err)
		}
		result.blocks = append(result.blocks, rpctest.ConvertBlock(block, receiptsByTxHash(candidate.Receipts)))
		result.stateRoots[block.NumberU64()] = candidate.Block.StateRoot
	}
	return result, nil
}

// replayBlock executes a recorded block on top of the ledger's head, checks the
// result against the recorded header, and commits it.
func replayBlock(
	ledger gossip.Ledger,
	chainConfig *params.ChainConfig,
	block *types.Block,
) (*gossip.BlockCandidate, error) {
	head, err := ledger.Head()
	if err != nil {
		return nil, err
	}
	if next := head.Block().Number + 1; next != block.NumberU64() {
		return nil, fmt.Errorf("the next block of the ledger is %d", next)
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
		return nil, fmt.Errorf("failed to begin: %w", err)
	}
	executing.Run(block.Transactions())
	finalized, err := executing.Finalize()
	if err != nil {
		return nil, fmt.Errorf("failed to finalize: %w", err)
	}

	candidate := finalized.Candidate()
	if err := checkCandidate(candidate, chainConfig, block); err != nil {
		return nil, err
	}

	// Sonic's header differs from the recorded one, and so does its hash.
	for _, receipt := range candidate.Receipts {
		receipt.BlockHash = block.Hash()
		for _, log := range receipt.Logs {
			log.BlockHash = block.Hash()
		}
	}
	finalized.Commit().Publish()
	return candidate, nil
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

// openLiveState returns the writable state of a store that holds no blocks yet.
func openLiveState(store *evmstore.Store) (state.StateDB, error) {
	current, err := store.GetCurrentStateDb()
	if err != nil {
		return nil, fmt.Errorf("failed to open the empty state: %w", err)
	}
	root := current.GetStateHash()
	current.Release()

	db, err := store.GetLiveStateDb(hash.Hash(root))
	if err != nil {
		return nil, fmt.Errorf("failed to open the live state: %w", err)
	}
	return db, nil
}

// applyGenesisAlloc writes the genesis accounts to the state, as block 0.
func applyGenesisAlloc(db state.StateDB, accounts types.GenesisAlloc) error {
	db.BeginBlock(0)
	db.SetTxContext(common.Hash{}, 0, 0)
	for addr, account := range accounts {
		if account.Balance != nil {
			balance, overflow := uint256.FromBig(account.Balance)
			if overflow {
				return fmt.Errorf("balance of account %s exceeds 256 bits", addr)
			}
			db.AddBalance(addr, balance, tracing.BalanceIncreaseGenesisBalance)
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
	if err := evmstore.EndBlockAndCommit(db, 0); err != nil {
		return fmt.Errorf("failed to commit the genesis allocation: %w", err)
	}
	return nil
}

// receiptsByTxHash indexes receipts by the hash of the transaction they belong to.
func receiptsByTxHash(receipts types.Receipts) map[common.Hash]*types.Receipt {
	byHash := make(map[common.Hash]*types.Receipt, len(receipts))
	for _, receipt := range receipts {
		byHash[receipt.TxHash] = receipt
	}
	return byHash
}
