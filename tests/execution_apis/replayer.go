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

	"github.com/0xsoniclabs/sonic/api/rpctest"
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
)

// BuildBackendFromReplay executes a recorded chain and returns an RPC backend
// serving the result. rawBlocks are the blocks after the genesis block, in order.
//
// The blocks are run by Sonic's ledger and transaction processing, but in the
// environment recorded in their headers rather than in one derived from Sonic's
// rules; see recordedEVM. The ledger commits the world state, its archive, the
// transactions, the receipts and the log index to the evmstore.Store the live node
// uses, so that the RPC layer reads what Sonic wrote; see replayBackend. The block
// history consists of the recorded blocks.
func BuildBackendFromReplay(
	t *testing.T,
	genesis *core.Genesis,
	rawBlocks []*types.Block,
) (*replayBackend, error) {
	chainConfig := genesis.Config
	// The Sonic rules do not express the replayed chain's fork schedule (the chain
	// config does), but the RPC layer still consults them, so they have to follow
	// the chain's upgrade history.
	upgrades, err := rpctest.UpgradesFromChainConfigAndHistory(chainConfig, rawBlocks)
	if err != nil {
		return nil, fmt.Errorf("failed to derive network rules from chain config: %w", err)
	}
	store, err := replayChain(t, genesis, rawBlocks)
	if err != nil {
		return nil, err
	}
	headState, err := store.GetLiveStateDb(hash.Hash(store.GetLatestBlock().StateRoot))
	if err != nil {
		return nil, fmt.Errorf("failed to open the head state: %w", err)
	}

	// Historic-state requests are served from the archive the replay committed.
	// Its roots are Sonic's: the recorded ones are over a different state encoding.
	stateAt := func(number uint64) (state.StateDB, error) {
		block := store.GetBlock(idx.Block(number))
		if block == nil {
			return nil, fmt.Errorf("block %d was not replayed", number)
		}
		return store.GetBlockStateDb(new(big.Int).SetUint64(number), block.StateRoot)
	}

	history := []rpctest.Block{rpctest.ConvertBlock(genesis.ToBlock())}
	for _, block := range rawBlocks {
		history = append(history, rpctest.ConvertBlock(block))
	}
	builder := rpctest.NewBackendBuilder(t).
		WithChainID(chainConfig.ChainID.Uint64()).
		WithEvmChainConfig(chainConfig).
		WithStateDB(headState).
		WithStateProvider(stateAt).
		// Messages have to be re-executed with the VM semantics the blocks were
		// replayed with. Otherwise, Sonic's excess-gas charge would make a traced or
		// estimated call report more gas than the recorded receipts do.
		WithEthereumVmSemantics().
		WithBlockHistory(history)
	for height, effective := range upgrades {
		builder = builder.WithUpgrade(height, effective)
	}
	return &replayBackend{Backend: builder.Build(), evmStore: store.Store}, nil
}

// replayChain executes the recorded blocks on top of the genesis allocation and
// returns the store holding the result, which is closed when the test ends. Every
// block has to use the recorded amount of gas and produce the recorded receipts.
//
// Block rewards, withdrawals and the system calls other than the one of EIP-2935
// are not applied, so the state may differ from the recorded chain's in their
// effects.
func replayChain(
	t *testing.T,
	genesis *core.Genesis,
	rawBlocks []*types.Block,
) (*recordedChainStore, error) {
	evmStore := evmstore.NewStore(memorydb.New(), gossip.MemTestStoreConfig(t.TempDir()).EVM, nil)
	if err := evmStore.Open(); err != nil {
		return nil, fmt.Errorf("failed to open EVM store: %w", err)
	}
	t.Cleanup(func() {
		if err := evmStore.Close(); err != nil {
			t.Errorf("failed to close EVM store: %v", err)
		}
	})

	db, err := openLiveState(evmStore)
	if err != nil {
		return nil, err
	}
	if err := applyGenesisAlloc(db, genesis.Alloc); err != nil {
		return nil, err
	}

	store := newRecordedChainStore(evmStore, genesis.ToBlock(), rawBlocks, db.GetStateHash())
	ledger := gossip.NewLedger(
		store,
		newRecordedEVM(genesis.Config, rawBlocks),
		nil,  // no block feed
		true, // index transactions
	)
	for _, block := range rawBlocks {
		if err := replayBlock(ledger, genesis.Config, block); err != nil {
			return nil, fmt.Errorf("failed to replay block %d: %w", block.NumberU64(), err)
		}
	}
	return store, nil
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
		receipt.BlockHash = block.Hash()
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
