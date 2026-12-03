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
	"time"

	"path/filepath"

	"github.com/0xsoniclabs/sonic/api/ethapi"
	"github.com/0xsoniclabs/sonic/api/rpctest"
	"github.com/0xsoniclabs/sonic/cmd/sonictool/db"
	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/evmcore/core_types"
	"github.com/0xsoniclabs/sonic/gossip"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/evmmodule"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/integration/makegenesis"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/drivertype"
	"github.com/0xsoniclabs/sonic/inter/iblockproc"
	"github.com/0xsoniclabs/sonic/inter/ier"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/genesis"
	"github.com/0xsoniclabs/sonic/opera/genesisstore"
	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/Fantom-foundation/lachesis-base/inter/pos"
	"github.com/Fantom-foundation/lachesis-base/lachesis"
	"github.com/Fantom-foundation/lachesis-base/utils/cachescale"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/consensus/misc/eip4844"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

// BuildBackendFromReplay replays a recorded chain through a real Sonic ledger and
// returns an RPC backend serving the result.
//
// The blocks are executed by the production block-processing pipeline
// (gossip.Ledger: BeginBlock -> Run -> Finalize) over a store initialized from the
// chain's genesis allocation. Every part of the block environment that Sonic would
// otherwise derive from its own rules -- the EVM fork schedule, the coinbase, the
// base fee, the blob base fee, the header gas limit, and the difficulty -- is
// instead taken from the recorded header, so the recorded chain is reproduced
// rather than reinterpreted.
//
// The block history the backend serves is built from the recorded headers, not
// from the blocks the ledger assembles: Sonic's block assembly cannot reproduce a
// foreign header (uncle hash, nonce, extra data and withdrawals are all fixed to
// Sonic's values), so only the recorded headers may be reported. What the ledger
// contributes is the execution: the receipts and the world state.
//
// Along with the backend, the EVM store the replay committed its receipts, its
// transaction positions and its log index to is returned: the log-filter API is
// served from those production indexes rather than from the block history.
//
// rawBlocks are the blocks after the genesis block, in order. The ledger is closed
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
	// config does), but they still select the VM configuration and the
	// Sonic-specific transaction semantics, so they have to follow the chain's
	// upgrade history.
	upgrades, err := rpctest.UpgradesFromChainConfigAndHistory(chainConfig, rawBlocks)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to derive network rules from chain config: %w", err)
	}
	rulesAt := func(height idx.Block) opera.Rules {
		effective, _ := rpctest.UpgradesAt(upgrades, height)
		rules := opera.FakeNetRules(effective)
		rules.NetworkID = chainID
		return rules
	}

	genesisBlock := genesis.ToBlock()
	replay, err := replayOnLedger(t, genesis, genesisBlock, rawBlocks, chainConfig, rulesAt)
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
		// the blocks were replayed under, which chainOverridesFor requests through
		// ChainOverrides.EthereumVmSemantics. Sonic's excess-gas charge is what
		// separates the two: it burns 10% of the gas a message leaves unused, so a
		// traced or estimated call would report more gas than the block execution
		// that produced the recorded receipts did.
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

// replayOnLedger executes the recorded blocks on a ledger opened over a store
// initialized from the genesis allocation, and returns the resulting block history
// together with the world state the replay left behind and the EVM store the
// replay committed the blocks' receipts, transaction positions, logs and archive
// states to.
//
// The ledger is the production one (gossip.NewLedger), driven the way the
// consensus drives it: Head, BeginBlock, Run, Finalize, Commit, Publish. Two
// test-side adapters make a foreign chain fit:
//   - the EVM module is evmmodule.NewForForeignChain, which takes the block
//     environment (coinbase, fees, gas limit, difficulty, fork schedule) from
//     the recorded header and runs Ethereum VM semantics, and
//   - the store is wrapped by recordedChainStore, which serves the recorded
//     headers to the EVM and stamps the recorded block hashes onto the receipts
//     and logs the ledger indexes.
func replayOnLedger(
	t *testing.T,
	genesis *core.Genesis,
	genesisBlock *types.Block,
	rawBlocks []*types.Block,
	chainConfig *params.ChainConfig,
	rulesAt func(idx.Block) opera.Rules,
) (*replayResult, error) {

	store, err := openStoreFromGenesis(t, genesis, rulesAt(0))
	if err != nil {
		return nil, err
	}

	allBlocks := append([]*types.Block{genesisBlock}, rawBlocks...)
	wrapped := newRecordedChainStore(store, allBlocks)

	envAt := func(number idx.Block) *evmmodule.ForeignBlockEnv {
		return foreignEnvFor(chainConfig, allBlocks[number].Header())
	}
	ledger := gossip.NewLedger(wrapped, evmmodule.NewForForeignChain(envAt), nil, true)

	head, err := ledger.Head()
	if err != nil {
		return nil, fmt.Errorf("failed to read ledger head: %w", err)
	}

	blocks := make([]rpctest.Block, 0, len(rawBlocks)+1)
	blocks = append(blocks, rpctest.ConvertBlock(genesisBlock, nil))

	stateRoots := make(map[uint64]common.Hash, len(rawBlocks)+1)
	stateRoots[0] = common.Hash(head.Block().StateRoot)

	for _, block := range rawBlocks {
		header := block.Header()
		if head.Block().Number+1 != block.NumberU64() {
			return nil, fmt.Errorf("ledger head %d does not precede block %d", head.Block().Number, block.NumberU64())
		}

		executing, err := head.BeginBlock(gossip.BlockParams{
			Time: inter.Timestamp(block.Time() * 1e9),
			// Epoch is left zero: a foreign chain has no Sonic epochs, and the epoch
			// feeds neither the execution nor the reported header.
			PrevRandao: header.MixDigest,
			GasLimit:   header.GasLimit,
			// The block's transactions have already been produced, so the whole block
			// gas limit is granted and none of them is skipped for want of budget.
			UserTransactionsGasLimit: header.GasLimit,
			Rules:                    rulesAt(idx.Block(block.NumberU64())),
		}, func(*core_types.Log) {})
		if err != nil {
			return nil, fmt.Errorf("failed to begin block %d: %w", block.NumberU64(), err)
		}

		// All of the block's transactions are replayed in their recorded order as a
		// single batch, which reproduces their order -- and thus their indexes -- in
		// the block.
		executing.Run(block.Transactions())
		finalized, err := executing.Finalize()
		if err != nil {
			return nil, fmt.Errorf("failed to finalize block %d: %w", block.NumberU64(), err)
		}
		candidate := finalized.Candidate()
		if candidate.NumSkipped != 0 {
			return nil, fmt.Errorf(
				"block %d: %d of %d transactions were skipped during replay",
				block.NumberU64(), candidate.NumSkipped, len(block.Transactions()),
			)
		}
		stampBlockHash(candidate.Receipts, block.Hash())

		// Committing writes the block's receipts, transaction positions and logs to
		// the store, which is where the log-filter API reads them from. The block
		// is then made the head, as the consensus does on a running node.
		committed := finalized.Commit()
		blockState := store.GetBlockState().Copy()
		blockState.LastBlock = iblockproc.BlockCtx{
			Idx:  idx.Block(candidate.Block.Number),
			Time: candidate.Block.Time,
		}
		store.SetBlockEpochState(blockState, store.GetEpochState())
		committed.Publish()

		blocks = append(blocks, rpctest.ConvertBlock(block, receiptsByTxHash(candidate.Receipts)))
		stateRoots[block.NumberU64()] = common.Hash(candidate.Block.StateRoot)

		if head, err = ledger.Head(); err != nil {
			return nil, fmt.Errorf("failed to read ledger head after block %d: %w", block.NumberU64(), err)
		}
	}

	evmStore := store.EvmStore()
	headState, err := evmStore.GetLiveStateDb(hash.Hash(head.Block().StateRoot))
	if err != nil {
		return nil, fmt.Errorf("failed to open head state: %w", err)
	}
	if err := waitForArchive(evmStore, uint64(len(rawBlocks))); err != nil {
		return nil, err
	}

	return &replayResult{
		blocks:     blocks,
		headState:  headState,
		evmStore:   evmStore,
		stateRoots: stateRoots,
	}, nil
}

// openStoreFromGenesis creates a Sonic store whose block 0 holds the genesis
// allocation of the recorded chain. It follows the path a node takes: a genesis
// file is built and imported into a fresh data directory.
func openStoreFromGenesis(t *testing.T, genesisSpec *core.Genesis, rules opera.Rules) (*gossip.Store, error) {
	accounts := genesisSpec.Alloc

	genesisStore, err := buildGenesisStore(accounts, rules, inter.Timestamp(genesisSpec.Timestamp*1e9), t.TempDir())
	if err != nil {
		return nil, fmt.Errorf("failed to build genesis: %w", err)
	}
	defer func() {
		if err := genesisStore.Close(); err != nil {
			t.Errorf("failed to close genesis store: %v", err)
		}
	}()

	// The genesis has no validators: the store is driven by a ledger replaying
	// a recorded chain, not by a consensus that would need them. The node's
	// genesis import refuses such a genesis, so it is applied to the store
	// directly.
	dataDir := t.TempDir()
	storeConfig := gossip.MemTestStoreConfig(dataDir)
	dbs, err := db.MakeDbProducer(filepath.Join(dataDir, "chaindata"), cachescale.Identity)
	if err != nil {
		return nil, fmt.Errorf("failed to open databases: %w", err)
	}
	store, err := gossip.NewStore(dbs, storeConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to open store: %w", err)
	}
	if err := store.ApplyGenesis(genesisStore.Genesis()); err != nil {
		return nil, fmt.Errorf("failed to apply genesis: %w", err)
	}
	if err := store.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit genesis: %w", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("failed to close store: %v", err)
		}
		if err := dbs.Close(); err != nil {
			t.Errorf("failed to close databases: %v", err)
		}
	})
	return store, nil
}

// buildGenesisStore builds a genesis holding only block 0 with the given
// accounts. Unlike makefakegenesis.ApplyGenesisJson it executes no genesis
// transactions, which would add a Sonic block 1 that the recorded chain does
// not have.
func buildGenesisStore(
	accounts types.GenesisAlloc,
	rules opera.Rules,
	blockZeroTime inter.Timestamp,
	tmpDir string,
) (*genesisstore.Store, error) {
	builder, err := makegenesis.NewGenesisBuilder(tmpDir)
	if err != nil {
		return nil, fmt.Errorf("failed to create genesis builder: %w", err)
	}
	for addr, account := range accounts {
		if account.Balance != nil {
			balance, overflow := uint256.FromBig(account.Balance)
			if overflow {
				return nil, fmt.Errorf("balance of account %s exceeds 256 bits", addr)
			}
			builder.AddBalance(addr, balance)
		}
		if len(account.Code) > 0 {
			builder.SetCode(addr, account.Code)
		}
		if account.Nonce != 0 {
			builder.SetNonce(addr, account.Nonce)
		}
		for key, value := range account.Storage {
			builder.SetStorage(addr, key, value)
		}
	}

	blockHash, stateRoot, err := builder.FinalizeBlockZero(rules, blockZeroTime)
	if err != nil {
		return nil, fmt.Errorf("failed to finalize block zero: %w", err)
	}
	builder.SetCurrentEpoch(ier.LlrIdxFullEpochRecord{
		LlrFullEpochRecord: ier.LlrFullEpochRecord{
			BlockState: iblockproc.BlockState{
				LastBlock:             iblockproc.BlockCtx{Idx: 0, Time: blockZeroTime},
				FinalizedStateRoot:    hash.Hash(stateRoot),
				EpochCheaters:         lachesis.Cheaters{},
				ValidatorStates:       make([]iblockproc.ValidatorBlockState, 0),
				NextValidatorProfiles: make(map[idx.ValidatorID]drivertype.Validator),
			},
			EpochState: iblockproc.EpochState{
				Epoch:             1,
				EpochStart:        blockZeroTime + 1,
				PrevEpochStart:    blockZeroTime,
				EpochStateRoot:    hash.Hash(stateRoot),
				Validators:        pos.NewBuilder().Build(),
				ValidatorStates:   make([]iblockproc.ValidatorEpochState, 0),
				ValidatorProfiles: make(map[idx.ValidatorID]drivertype.Validator),
				Rules:             rules,
				EpochEndBlockHash: hash.Hash(blockHash),
			},
		},
		Idx: 1,
	})
	builder.AddCurrentEpoch()
	return builder.Build(genesis.Header{
		GenesisID:   builder.CurrentHash(),
		NetworkID:   rules.NetworkID,
		NetworkName: rules.Name,
	})
}

// recordedChainStore is the ledger's store for a replayed foreign chain. Sonic's
// block assembly cannot reproduce a foreign header, so the blocks the ledger
// writes have Sonic hashes. This wrapper keeps the recorded chain authoritative
// where it is observable:
//   - the EVM reads the parent header and the BLOCKHASH history from the
//     recorded headers, and
//   - the receipts and logs the ledger indexes carry the recorded block hash.
type recordedChainStore struct {
	*gossip.Store
	headers map[uint64]*evmcore.EvmHeader
}

func newRecordedChainStore(store *gossip.Store, blocks []*types.Block) *recordedChainStore {
	headers := make(map[uint64]*evmcore.EvmHeader, len(blocks))
	for _, block := range blocks {
		evmHeader := evmcore.ConvertFromEthHeader(block.Header())
		// ConvertFromEthHeader does not fill in the hash; the recorded one is needed
		// for BLOCKHASH and as the next block's parent hash.
		evmHeader.Hash = block.Hash()
		headers[block.NumberU64()] = evmHeader
	}
	return &recordedChainStore{Store: store, headers: headers}
}

// Header implements evmcore.DummyChain over the recorded headers.
func (s *recordedChainStore) Header(hash common.Hash, number uint64) *evmcore.EvmHeader {
	header, found := s.headers[number]
	if !found {
		return nil
	}
	if hash != (common.Hash{}) && header.Hash != hash {
		return nil
	}
	return header
}

func (s *recordedChainStore) SetReceipts(n idx.Block, receipts types.Receipts) {
	if header, found := s.headers[uint64(n)]; found {
		stampBlockHash(receipts, header.Hash)
	}
	s.Store.SetReceipts(n, receipts)
}

func (s *recordedChainStore) IndexLogs(logs ...*types.Log) {
	for _, log := range logs {
		if header, found := s.headers[log.BlockNumber]; found {
			log.BlockHash = header.Hash
		}
	}
	s.Store.IndexLogs(logs...)
}

func (s *recordedChainStore) SetCachedEvmBlock(n idx.Block, b *evmcore.EvmBlock) {
	if header, found := s.headers[uint64(n)]; found {
		b.Hash = header.Hash
	}
	s.Store.SetCachedEvmBlock(n, b)
}

// stampBlockHash sets the block hash of the receipts and their logs.
func stampBlockHash(receipts types.Receipts, blockHash common.Hash) {
	for _, receipt := range receipts {
		receipt.BlockHash = blockHash
		for _, log := range receipt.Logs {
			log.BlockHash = blockHash
		}
	}
}

// waitForArchive blocks until the archive of the given EVM store has caught up
// with the replayed chain.
//
// The block processing commits a block's state asynchronously whenever the
// block is older than an hour, which every block of a recorded chain is. The
// archive therefore lags behind the replay by an unbounded amount, and a
// historic-state request served before it has caught up would fail or, worse,
// report the state of an earlier block.
func waitForArchive(evmStore *evmstore.Store, lastBlock uint64) error {
	const (
		timeout  = 60 * time.Second
		interval = 10 * time.Millisecond
	)

	deadline := time.Now().Add(timeout)
	for {
		height, empty, err := evmStore.GetArchiveBlockHeight()
		if err != nil {
			return fmt.Errorf("failed to read archive block height: %w", err)
		}
		if !empty && height >= lastBlock {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf(
				"the archive did not catch up with the replay within %v: at block %d of %d (empty: %t)",
				timeout, height, lastBlock, empty,
			)
		}
		time.Sleep(interval)
	}
}

// foreignEnvFor derives the block environment of a recorded foreign header.
func foreignEnvFor(chainConfig *params.ChainConfig, header *types.Header) *evmmodule.ForeignBlockEnv {
	// A post-merge header encodes a zero difficulty, which is also how a block is
	// marked as post-merge for the EVM. A pre-merge header keeps its difficulty, so
	// that the DIFFICULTY opcode reports it and the timestamp-gated forks stay off.
	difficulty := new(big.Int)
	if header.Difficulty != nil {
		difficulty.Set(header.Difficulty)
	}

	env := &evmmodule.ForeignBlockEnv{
		EvmChainConfig: chainConfig,
		Coinbase:       header.Coinbase,
		BaseFee:        header.BaseFee,
		GasLimit:       header.GasLimit,
		Difficulty:     difficulty,
	}
	if header.ExcessBlobGas != nil {
		env.BlobBaseFee = eip4844.CalcBlobFee(chainConfig, header)
	}
	return env
}

// receiptsByTxHash indexes receipts by the hash of the transaction they belong to.
func receiptsByTxHash(receipts types.Receipts) map[common.Hash]*types.Receipt {
	byHash := make(map[common.Hash]*types.Receipt, len(receipts))
	for _, receipt := range receipts {
		byHash[receipt.TxHash] = receipt
	}
	return byHash
}
