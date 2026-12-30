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

package tests

import (
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	cc "github.com/0xsoniclabs/carmen/go/common"
	"github.com/0xsoniclabs/carmen/go/common/amount"
	carmen "github.com/0xsoniclabs/carmen/go/state"
	"github.com/0xsoniclabs/sonic/cmd/sonictool/db"
	"github.com/0xsoniclabs/sonic/cmd/sonictool/genesis"
	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/evmcore/core_types"
	"github.com/0xsoniclabs/sonic/gossip"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/evmmodule"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/netrules"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/integration/makefakegenesis"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/iblockproc"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/Fantom-foundation/lachesis-base/utils/cachescale"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/trie"
	"github.com/stretchr/testify/require"
)

// VerifyBlocks verifies the entire chain of blocks starting from the given
// genesis. It replays the blocks twice, on a standalone Carmen state and on a
// gossip ledger, ensuring that the resulting block hashes match the expected
// values.
func VerifyBlocks(
	t *testing.T,
	genesis *makefakegenesis.GenesisJson,
	blocks []*types.Block,
) {
	require := require.New(t)
	require.NotEmpty(blocks)
	require.Equal(uint64(0), blocks[0].NumberU64())

	verifyBlocksOnState(t, genesis, blocks)
	verifyBlocksOnLedger(t, genesis, blocks)
}

// verifyBlocksOnState verifies the chain of blocks by replaying them directly on
// a standalone Carmen state, checking the state root, gas usage, and receipts
// hash of each block, and re-deriving and comparing the full block hash.
func verifyBlocksOnState(
	t *testing.T,
	genesis *makefakegenesis.GenesisJson,
	blocks []*types.Block,
) {
	require := require.New(t)

	// Create a new state-DB instance.
	state, err := NewState(t.TempDir())
	require.NoError(err)
	defer func() {
		require.NoError(state.Close())
	}()

	// Load the genesis into the state-DB.
	require.NoError(state.ApplyGenesis(genesis))
	require.Equal(blocks[0].Root(), state.GetStateRoot())

	// Verify all blocks by replaying them on the state-DB.
	for i, block := range blocks {
		receipts, err := state.ApplyBlock(
			genesis.Rules,
			block,
		)
		require.NoError(err, "failed to apply block %d", block.NumberU64())
		require.Equal(len(block.Transactions()), len(receipts))

		// Check the state root.
		require.Equal(block.Root(), state.GetStateRoot(),
			"block %d: state root mismatch", block.NumberU64(),
		)

		// Check the reported gas used.
		usedGas := uint64(0)
		for _, r := range receipts {
			usedGas += r.GasUsed
			require.Equal(usedGas, r.CumulativeGasUsed)
		}
		require.Equal(block.GasUsed(), usedGas,
			"block %d, tx %d: gas used mismatch", block.NumberU64(), i,
		)

		// Check the receipts hash.
		receiptsHash := types.DeriveSha(receipts, trie.NewStackTrie(nil))
		require.Equal(block.ReceiptHash(), receiptsHash,
			"block %d, tx %d: receipts hash mismatch", block.NumberU64(), i,
		)

		// Check the full block hash.
		nanos, duration, err := inter.DecodeExtraData(block.Header().Extra)
		require.NoError(err, "block %d: failed to decode extra data", block.NumberU64())
		builder := inter.NewBlockBuilder().
			WithNumber(block.NumberU64()).
			WithParentHash(block.ParentHash()).
			WithTime(inter.Timestamp(block.Time()*1e9 + uint64(nanos))).
			WithDuration(duration).
			WithGasLimit(block.GasLimit()).
			WithBaseFee(block.BaseFee()).
			WithPrevRandao(block.MixDigest()).
			WithStateRoot(state.GetStateRoot()).
			WithGasUsed(usedGas)
		for i, tx := range block.Transactions() {
			builder.AddTransaction(tx, receipts[i])
		}

		restored := builder.Build()
		require.Equal(restored.GetEthereumHeader(), block.Header())
		require.Equal(restored.GetEthereumHeader().Time, block.Time(),
			"block %d: timestamp mismatch", block.NumberU64(),
		)

		require.Equal(block.Hash(), restored.Hash(),
			"block %d: block hash mismatch", block.NumberU64(),
		)
	}
}

// verifyBlocksOnLedger verifies the chain of blocks by replaying them on a
// gossip ledger in replay mode, checking the state root, gas usage, and block
// hash of each block.
func verifyBlocksOnLedger(
	t *testing.T,
	genesisJson *makefakegenesis.GenesisJson,
	blocks []*types.Block,
) {
	require := require.New(t)

	genesisStore, err := makefakegenesis.ApplyGenesisJson(genesisJson, t.TempDir())
	require.NoError(err)
	defer func() { require.NoError(genesisStore.Close()) }()

	dataDir := t.TempDir()
	storeConfig := gossip.MemTestStoreConfig(dataDir)
	require.NoError(genesis.ImportGenesisStore(genesis.ImportParams{
		GenesisStore: genesisStore,
		DataDir:      dataDir,
		CacheRatio:   cachescale.Identity,
		LiveDbCache:  storeConfig.EVM.StateDb.LiveCache,
		ArchiveCache: storeConfig.EVM.StateDb.ArchiveCache,
	}))

	dbs, err := db.MakeDbProducer(filepath.Join(dataDir, "chaindata"), cachescale.Identity)
	require.NoError(err)
	store, err := gossip.NewStore(dbs, storeConfig)
	require.NoError(err)
	require.NoError(store.EvmStore().Open())
	defer func() {
		require.NoError(store.Close())
		require.NoError(dbs.Close())
	}()

	ledger := gossip.NewLedger(store, evmmodule.NewForReplay(nil), nil, false)

	// Check the last block the genesis wrote into the store.
	head, err := ledger.Head()
	require.NoError(err)
	firstReplayed := head.Block().Number + 1
	require.LessOrEqual(firstReplayed, uint64(len(blocks)))
	require.Equal(blocks[firstReplayed-1].Hash(), head.Block().Hash())

	// Verify all later blocks by replaying them on the ledger.
	for i := firstReplayed; i < uint64(len(blocks)); i++ {
		block := blocks[i]

		nanos, _, err := inter.DecodeExtraData(block.Header().Extra)
		require.NoError(err)

		executing, err := head.BeginBlock(gossip.BlockParams{
			Time: inter.Timestamp(block.Time()*1e9 + uint64(nanos)),
			// Epoch stays zero: it is not hashed, and the state reader drops a
			// parent's base fee unless it knows that epoch's rules, which it
			// hard-codes for epoch 0 but lacks for epochs begun after genesis.
			PrevRandao:               block.MixDigest(),
			GasLimit:                 block.GasLimit(),
			UserTransactionsGasLimit: block.GasLimit(),
			Rules:                    genesisJson.Rules,
		}, func(*core_types.Log) {})
		require.NoError(err)

		executing.Run(block.Transactions())
		finalized, err := executing.Finalize()
		require.NoError(err)
		candidate := finalized.Candidate()

		require.Zero(candidate.NumSkipped)
		require.Equal(block.Root(), common.Hash(candidate.Block.StateRoot))
		require.Equal(block.GasUsed(), candidate.Block.GasUsed)
		require.Equal(block.Hash(), candidate.Block.Hash())

		// Make the block the head, which the consensus does on a running node.
		committed := finalized.Commit()
		blockState := store.GetBlockState().Copy()
		blockState.LastBlock = iblockproc.BlockCtx{Idx: idx.Block(candidate.Block.Number)}
		store.SetBlockEpochState(blockState, store.GetEpochState())
		committed.Publish()
		head, err = ledger.Head()
		require.NoError(err)
	}
}

// --- Block Replay Infrastructure ---

// State is an abstraction of the Chain State Database. It tracks the balances,
// nonces, codes, and storage states of accounts in the blockchain and provides
// transaction support for modifying these states.
//
// This type is an adapter for the Carmen state database, providing custom top
// level methods for managing instances in the context of the replay tool.
type State struct {
	db               carmen.StateDB
	blockHashHistory *blockHashHistory
}

// StateParameters is a configuration struct for creating a new State instance.
type StateParameters struct {
	Directory string
}

// NewState creates a new State instance with the given parameters. The
// resulting state database is empty.
//
// Successfully created instances must be closed using the Close method.
func NewState(dir string) (*State, error) {
	err := os.MkdirAll(dir, 0700)
	if err != nil {
		return nil, fmt.Errorf("failed to create state dir %q; %v", dir, err)
	}

	archive := carmen.NoArchive

	state, err := carmen.NewState(carmen.Parameters{
		Directory:    dir,
		Variant:      "go-file",
		Schema:       carmen.Schema(5),
		Archive:      archive,
		LiveCache:    100 * 1024 * 1024, // 100MB
		ArchiveCache: 100 * 1024 * 1024, // 100MB
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create state: %v", err)
	}
	db := carmen.CreateCustomStateDBUsing(state, 0)
	return &State{db: db, blockHashHistory: &blockHashHistory{}}, nil
}

// Close closes the state database and releases any resources associated with it.
// After calling Close, the State instance should not be used anymore.
// If the state database was already closed, this method has no effect.
func (s *State) Close() error {
	if s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}

// GetStateRoot returns the current state root hash of the state database.
func (s *State) GetStateRoot() common.Hash {
	return common.Hash(s.db.GetHash())
}

// ApplyGenesis applies the genesis data from the specified file on this state.
func (s *State) ApplyGenesis(genesis *makefakegenesis.GenesisJson) error {
	// apply the genesis accounts to the state
	s.db.BeginBlock()
	s.db.BeginTransaction()
	for _, account := range genesis.Accounts {
		address := account.Address
		if len(account.Code) != 0 {
			s.db.SetCode(cc.Address(address), account.Code)
		}

		var balance amount.Amount
		if account.Balance != nil {
			balance = amount.NewFromUint256(account.Balance)
		}
		s.db.AddBalance(cc.Address(address), balance)
		s.db.SetNonce(cc.Address(address), account.Nonce)
		for key, value := range account.Storage {
			s.db.SetState(cc.Address(address), cc.Key(key), cc.Value(value))
		}
		if address == netrules.GetAddress() && genesis.Rules.Upgrades.Canto {
			storage, err := netrules.InitialStorage(genesis.Rules)
			if err != nil {
				return err
			}
			for key, value := range storage {
				s.db.SetState(cc.Address(address), cc.Key(key), cc.Value(value))
			}
		}
	}
	s.db.EndTransaction()
	staged, err := s.db.EndBlock(0)
	if err != nil {
		return fmt.Errorf("failed to end genesis block: %w", err)
	}
	if staged == nil {
		return fmt.Errorf("staged block is nil after genesis")
	}
	handle, err := staged.Commit()
	if err != nil {
		return fmt.Errorf("failed to commit genesis block: %w", err)
	}
	if handle != nil {
		if err := handle.Wait(); err != nil {
			return fmt.Errorf("failed to wait for genesis commit: %w", err)
		}
	}
	return s.db.Check()
}

// ApplyBlock applies the given block to this state, processing all transactions
// and updating the state accordingly. It returns the receipts of the transactions
// in the block, or an error if the block could not be processed.
func (s *State) ApplyBlock(
	rules opera.Rules,
	block *types.Block,
) (types.Receipts, error) {

	chainConfig := opera.CreateTransientEvmChainConfig(
		rules.NetworkID,
		[]opera.UpgradeHeight{{Height: 0, Upgrades: rules.Upgrades}},
		idx.Block(block.NumberU64()),
	)

	processor := evmcore.NewStateProcessorForReplay(
		chainConfig,
		historyAdapter{history: s.blockHashHistory},
		rules.Upgrades,
	)

	evmBlock := &evmcore.EvmBlock{
		EvmHeader: evmcore.EvmHeader{
			Number:      block.Number(),
			ParentHash:  block.ParentHash(),
			Time:        inter.Timestamp(block.Time() * 1e9),
			GasLimit:    block.GasLimit(),
			PrevRandao:  block.Header().MixDigest,
			BaseFee:     block.BaseFee(),
			BlobBaseFee: big.NewInt(1),
		},
		Transactions: block.Transactions(),
	}

	stateDb := evmstore.CreateCarmenStateDb(s.db, nil)

	vmConfig := opera.GetVmConfig(rules)
	gasLimit := block.GasLimit()

	s.blockHashHistory.SetBlockHash(block.NumberU64()-1, block.ParentHash())

	s.db.BeginBlock()
	var usedGas uint64
	processed := processor.Process(
		evmBlock,
		stateDb,
		freeze.NewUncachedRegistryChecker(rules.Upgrades, stateDb),
		vmConfig,
		gasLimit,
		&usedGas,
		0, // tx index offset
		nil,
		math.MaxUint64, // the blocks have already been produced, the size limit is not relevant for the replay
	).ProcessedTransactions

	receipts := types.Receipts{}
	for i, cur := range processed {
		if cur.Receipt == nil {
			return nil, fmt.Errorf("failed to process tx %d in block %d", i, block.NumberU64())
		}
		receipts = append(receipts, cur.Receipt)
	}

	staged, err := s.db.EndBlock(block.NumberU64())
	if err != nil {
		return nil, fmt.Errorf("failed to end block %d: %w", block.NumberU64(), err)
	}
	if staged == nil {
		return nil, fmt.Errorf("staged block is nil after processing block %d", block.NumberU64())
	}
	handle, err := staged.Commit()
	if err != nil {
		return nil, fmt.Errorf("failed to commit block %d: %w", block.NumberU64(), err)
	}
	if handle != nil {
		if err := handle.Wait(); err != nil {
			return nil, fmt.Errorf("failed to wait for commit of block %d: %w", block.NumberU64(), err)
		}
	}

	return receipts, s.db.Check()
}

// --- block hash history tracking ---

// blockHashHistory keeps track of the last 256 block hashes. This is required
// for the BLOCKHASH opcode in the EVM.
type blockHashHistory struct {
	historicHashes [256]common.Hash
}

func (b *blockHashHistory) GetBlockHash(number uint64) common.Hash {
	return b.historicHashes[number%256]
}

func (b *blockHashHistory) SetBlockHash(number uint64, hash common.Hash) {
	b.historicHashes[number%256] = hash
}

// --- block hash history adapter ---

// historyAdapter implements the evmcore.DummyChain interface, allowing it to
// be used with the EVM state processor to serve historic block hashes.
type historyAdapter struct {
	history *blockHashHistory
}

func (h historyAdapter) Header(_ common.Hash, number uint64) *evmcore.EvmHeader {
	// The only information required from the header is the block number, the
	// block's hash, and the parent hash. Everything else is ignored by the EVM.
	return &evmcore.EvmHeader{
		Number:     big.NewInt(int64(number)),
		Hash:       h.history.GetBlockHash(number),
		ParentHash: h.history.GetBlockHash(number - 1),
	}
}
