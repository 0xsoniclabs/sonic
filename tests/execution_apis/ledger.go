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
	"math"
	"math/big"

	"github.com/0xsoniclabs/sonic/api/rpctest"
	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/evmcore/core_types"
	"github.com/0xsoniclabs/sonic/gossip"
	"github.com/0xsoniclabs/sonic/gossip/blockproc"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/consensus/misc/eip4844"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"
)

// This file adapts Sonic's ledger to a recorded Ethereum chain: the ledger runs
// on a recordedChainStore and executes blocks with a recordedEVM.

var (
	_ gossip.LedgerStore     = (*recordedChainStore)(nil)
	_ blockproc.EVM          = (*recordedEVM)(nil)
	_ blockproc.EVMProcessor = (*recordedEVMProcessor)(nil)
)

// recordedChainStore is the store of a ledger replaying a recorded chain. The
// transactions, receipts, logs and states are kept in the EVM store. The blocks
// Sonic assembles are only kept in memory, as the ledger needs them to find its
// head, while the EVM is served the recorded headers.
type recordedChainStore struct {
	*evmstore.Store
	headers map[uint64]*evmcore.EvmHeader
	blocks  map[idx.Block]*inter.Block
	latest  idx.Block
}

// newRecordedChainStore creates a store whose head is the genesis block. The
// state of the EVM store has to be the genesis state, with the given root.
func newRecordedChainStore(
	store *evmstore.Store,
	genesisBlock *types.Block,
	rawBlocks []*types.Block,
	genesisRoot common.Hash,
) *recordedChainStore {
	headers := map[uint64]*evmcore.EvmHeader{0: toEvmHeader(genesisBlock)}
	for _, block := range rawBlocks {
		headers[block.NumberU64()] = toEvmHeader(block)
	}
	genesis := inter.NewBlockBuilder().
		WithTime(inter.Timestamp(genesisBlock.Time() * 1e9)).
		WithStateRoot(genesisRoot).
		WithBaseFee(new(big.Int)).
		Build()
	return &recordedChainStore{
		Store:   store,
		headers: headers,
		blocks:  map[idx.Block]*inter.Block{0: genesis},
	}
}

// Header returns the recorded header of a block. It implements evmcore.DummyChain.
func (s *recordedChainStore) Header(hash common.Hash, number uint64) *evmcore.EvmHeader {
	header, found := s.headers[number]
	if !found || (hash != common.Hash{} && hash != header.Hash) {
		return nil
	}
	return header
}

func (s *recordedChainStore) GetLatestBlockIndex() idx.Block {
	return s.latest
}

func (s *recordedChainStore) GetLatestBlock() *inter.Block {
	return s.blocks[s.latest]
}

func (s *recordedChainStore) GetBlock(number idx.Block) *inter.Block {
	return s.blocks[number]
}

// SetBlock adds a block and makes it the latest one, which on a node is up to the
// consensus.
func (s *recordedChainStore) SetBlock(number idx.Block, block *inter.Block) {
	s.blocks[number] = block
	s.latest = number
}

// SetBlockIndex does nothing: the RPC backend finds blocks by their recorded hash.
func (s *recordedChainStore) SetBlockIndex(common.Hash, idx.Block) {}

// GetUpgradeHeights returns nothing: the forks are those of the recorded chain.
func (s *recordedChainStore) GetUpgradeHeights() []opera.UpgradeHeight {
	return nil
}

// recordedEVM executes the blocks of a recorded chain with Sonic's transaction
// processing, but in the environment recorded in their headers, under the forks
// of the recorded chain, and with Ethereum VM semantics.
type recordedEVM struct {
	chainConfig *params.ChainConfig
	blocks      map[idx.Block]*types.Block
}

func newRecordedEVM(chainConfig *params.ChainConfig, rawBlocks []*types.Block) *recordedEVM {
	blocks := make(map[idx.Block]*types.Block, len(rawBlocks))
	for _, block := range rawBlocks {
		blocks[idx.Block(block.NumberU64())] = block
	}
	return &recordedEVM{chainConfig: chainConfig, blocks: blocks}
}

// Start begins the recorded block of the given number. The parts of the
// environment the ledger passes in are ignored in favor of the recorded ones.
func (e *recordedEVM) Start(
	number idx.Block,
	_ inter.Timestamp,
	_ idx.Epoch,
	db state.StateDB,
	reader evmcore.DummyChain,
	onNewLog func(*core_types.Log),
	_ opera.Rules,
	_ *params.ChainConfig,
	_ common.Hash,
	_ evmcore.BlockExecutionMetrics,
) blockproc.EVMProcessor {
	db.BeginBlock(uint64(number))
	return &recordedEVMProcessor{
		chainConfig: e.chainConfig,
		block:       e.blocks[number],
		db:          db,
		reader:      reader,
		onNewLog:    onNewLog,
	}
}

type recordedEVMProcessor struct {
	chainConfig *params.ChainConfig
	block       *types.Block
	db          state.StateDB
	reader      evmcore.DummyChain
	onNewLog    func(*core_types.Log)

	gasUsed      uint64
	transactions types.Transactions
	receipts     types.Receipts
	numSkipped   int
}

func (p *recordedEVMProcessor) Execute(txs types.Transactions, gasLimit uint64, _ uint64) evmcore.ProcessSummary {
	header, vmConfig := p.environment()
	// No Sonic upgrade is enabled, so none of Sonic's features applies.
	var upgrades opera.Upgrades
	processor := evmcore.NewStateProcessorForReplay(p.chainConfig, p.reader, upgrades)
	summary := processor.ProcessWithDifficulty(
		evmcore.NewEvmBlock(header, txs),
		p.db,
		freeze.NewUncachedRegistryChecker(upgrades, p.db),
		vmConfig,
		gasLimit,
		&p.gasUsed,
		len(p.transactions),
		p.onNewLog,
		p.block.Difficulty(),
		math.MaxUint64, // the recorded block is complete, so its size is not limited
	)
	for _, processed := range summary.ProcessedTransactions {
		if processed.Receipt == nil {
			p.numSkipped++
			continue
		}
		p.transactions = append(p.transactions, processed.Transaction)
		p.receipts = append(p.receipts, processed.Receipt)
	}
	return summary
}

// environment returns the header and the VM configuration to execute the recorded
// block with.
func (p *recordedEVMProcessor) environment() (*evmcore.EvmHeader, vm.Config) {
	header := toEvmHeader(p.block)
	vmConfig := rpctest.EthereumVmConfig()
	if p.block.ExcessBlobGas() != nil {
		header.BlobBaseFee = eip4844.CalcBlobFee(p.chainConfig, p.block.Header())
	}

	// A zero difficulty marks a post-merge block. Sonic takes a zero prevRandao
	// for a pre-merge block instead, which would disable Shanghai and all later
	// forks. The EVM is thus created with a placeholder, which is replaced by the
	// recorded zero before any code runs.
	if p.block.Difficulty().Sign() == 0 && header.PrevRandao == (common.Hash{}) {
		header.PrevRandao = common.Hash{1}
		newInterpreter := vmConfig.Interpreter
		vmConfig.Interpreter = func(evm *vm.EVM) vm.Interpreter {
			evm.Context.Random = new(common.Hash)
			return newInterpreter(evm)
		}
	}
	return header, vmConfig
}

func (p *recordedEVMProcessor) Finalize() (*evmcore.EvmBlock, int, types.Receipts, error) {
	if err := evmstore.EndBlockAndCommit(p.db, p.block.NumberU64()); err != nil {
		return nil, 0, nil, err
	}
	header := toEvmHeader(p.block)
	header.Root = p.db.GetStateHash()
	header.GasUsed = p.gasUsed
	if header.BaseFee == nil {
		// Blocks before London have no base fee, but the ledger requires one.
		header.BaseFee = new(big.Int)
	}
	return evmcore.NewEvmBlock(header, p.transactions), p.numSkipped, p.receipts, nil
}

// toEvmHeader converts the header of a recorded block.
func toEvmHeader(block *types.Block) *evmcore.EvmHeader {
	header := evmcore.ConvertFromEthHeader(block.Header())
	// ConvertFromEthHeader does not fill in the block's hash.
	header.Hash = block.Hash()
	header.GasLimit = block.GasLimit()
	return header
}
